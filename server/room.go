package server

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"

	"phira-mp/common"
	"phira-mp/server/plugin"
)

const (
	RoomMaxUsers = 8
)

// InternalRoomState 房间内部状态
type InternalRoomState int

const (
	InternalStateSelectChart InternalRoomState = iota
	InternalStateWaitForReady
	InternalStatePlaying
)

// ToClientState 转换为客户端状态
func (s InternalRoomState) ToClientState(chartID *int32) common.RoomState {
	switch s {
	case InternalStateSelectChart:
		return common.RoomState{
			Type:    common.RoomStateSelectChart,
			ChartID: chartID,
		}
	case InternalStateWaitForReady:
		return common.RoomState{Type: common.RoomStateWaitingForReady}
	case InternalStatePlaying:
		return common.RoomState{Type: common.RoomStatePlaying}
	}
	return common.RoomState{Type: common.RoomStateSelectChart}
}

// Room 房间
type Room struct {
	ID    common.RoomId
	host  atomic.Value // *User
	state atomic.Int32 // InternalRoomState

	live   atomic.Bool
	locked atomic.Bool
	cycle  atomic.Bool

	maxUsers atomic.Int32
	contest  atomic.Bool

	users       sync.RWMutex
	userList    []*User
	monitors    sync.RWMutex
	monitorList []*User

	chart atomic.Value // *Chart

	// 游戏状态
	started sync.Map // map[int32]bool - 已准备的玩家
	results sync.Map // map[int32]*Record - 游戏结果
	aborted sync.Map // map[int32]bool - 放弃的玩家

	// late join：本局游戏中加入、被临时安置在 monitor 列表里的玩家
	// key=userID, value=true。本局结束时尝试转为正式玩家。
	lateJoinMonitors sync.Map

	server *Server
}

// NewRoom 创建新房间
func NewRoom(id common.RoomId, host *User, server *Server) *Room {
	r := &Room{
		ID:     id,
		server: server,
	}
	r.host.Store(host)
	r.state.Store(int32(InternalStateSelectChart))
	r.maxUsers.Store(int32(server.Config().DefaultMaxUsers))
	r.userList = []*User{host}
	return r
}

// GetHost 获取房主
func (r *Room) GetHost() *User {
	return r.host.Load().(*User)
}

// SetHost 设置房主
func (r *Room) SetHost(user *User) {
	r.host.Store(user)
}

// GetState 获取房间状态
func (r *Room) GetState() InternalRoomState {
	return InternalRoomState(r.state.Load())
}

// SetState 设置房间状态
func (r *Room) SetState(state InternalRoomState) {
	r.state.Store(int32(state))
}

// IsLive 是否直播中
func (r *Room) IsLive() bool {
	return r.live.Load()
}

// SetLive 设置直播状态
func (r *Room) SetLive(live bool) {
	r.live.Store(live)
}

// IsLocked 是否锁定
func (r *Room) IsLocked() bool {
	return r.locked.Load()
}

// SetLocked 设置锁定状态
func (r *Room) SetLocked(locked bool) {
	r.locked.Store(locked)

	r.server.EmitPluginEventAsync(&plugin.EventData{
		Type:   plugin.EventRoomLockChange,
		Player: r.server.BuildPlayerInfo(r.GetHost()),
		Room:   r.server.BuildRoomInfo(r),
		Extra:  map[string]interface{}{"locked": locked},
	})
}

// IsCycle 是否循环
func (r *Room) IsCycle() bool {
	return r.cycle.Load()
}

// SetCycle 设置循环状态
func (r *Room) SetCycle(cycle bool) {
	r.cycle.Store(cycle)

	r.server.EmitPluginEventAsync(&plugin.EventData{
		Type:   plugin.EventRoomCycleChange,
		Player: r.server.BuildPlayerInfo(r.GetHost()),
		Room:   r.server.BuildRoomInfo(r),
		Extra:  map[string]interface{}{"cycle": cycle},
	})
}

// GetChart 获取当前谱面
func (r *Room) GetChart() *Chart {
	chart := r.chart.Load()
	if chart == nil {
		return nil
	}
	return chart.(*Chart)
}

// SetChart 设置谱面
func (r *Room) SetChart(chart *Chart) {
	r.chart.Store(chart)
}

// GetClientRoomState 获取客户端房间状态
func (r *Room) GetClientRoomState(user *User) common.ClientRoomState {
	chart := r.GetChart()
	var chartID *int32
	if chart != nil {
		chartID = &chart.ID
	}

	users := r.GetAllUsers()
	userMap := make(map[int32]common.UserInfo)
	for _, u := range users {
		userMap[u.ID] = u.ToInfo()
	}

	// 检查是否已准备
	isReady := false
	if r.GetState() == InternalStateWaitForReady {
		_, isReady = r.started.Load(user.ID)
	}

	return common.ClientRoomState{
		ID:      r.ID,
		State:   r.GetState().ToClientState(chartID),
		Live:    r.IsLive(),
		Locked:  r.IsLocked(),
		Cycle:   r.IsCycle(),
		IsHost:  r.GetHost().ID == user.ID,
		IsReady: isReady,
		Users:   userMap,
	}
}

// AddUser 添加用户
func (r *Room) AddUser(user *User, monitor bool) bool {
	if monitor {
		r.monitors.Lock()
		r.monitorList = append(r.monitorList, user)
		r.monitors.Unlock()

		// 广播房间日志
		BroadcastRoomLog(r.ID.Value, fmt.Sprintf("观察者 %s(%d) 加入了房间", user.Name, user.ID))

		// 广播房间状态更新
		BroadcastRoomUpdate(r)

		return true
	}

	r.users.Lock()
	if len(r.userList) >= RoomMaxUsers {
		r.users.Unlock()
		return false
	}
	r.userList = append(r.userList, user)
	r.users.Unlock()

	// 广播房间日志
	BroadcastRoomLog(r.ID.Value, fmt.Sprintf("玩家 %s(%d) 加入了房间", user.Name, user.ID))

	// 广播房间状态更新
	BroadcastRoomUpdate(r)

	return true
}

// GetUsers 获取所有普通用户
func (r *Room) GetUsers() []*User {
	r.users.RLock()
	defer r.users.RUnlock()
	result := make([]*User, 0, len(r.userList))
	for _, u := range r.userList {
		if u != nil && !u.IsDisconnected() {
			result = append(result, u)
		}
	}
	return result
}

// GetMonitors 获取所有观察者
func (r *Room) GetMonitors() []*User {
	r.monitors.RLock()
	defer r.monitors.RUnlock()
	result := make([]*User, 0, len(r.monitorList))
	for _, u := range r.monitorList {
		if u != nil && !u.IsDisconnected() {
			result = append(result, u)
		}
	}
	return result
}

// GetAllUsers 获取所有用户（包括观察者）
func (r *Room) GetAllUsers() []*User {
	return append(r.GetUsers(), r.GetMonitors()...)
}

// RemoveUser 移除用户
func (r *Room) RemoveUser(userID int32) {
	r.users.Lock()
	defer r.users.Unlock()
	for i, u := range r.userList {
		if u.ID == userID {
			r.userList = append(r.userList[:i], r.userList[i+1:]...)
			break
		}
	}

	r.monitors.Lock()
	defer r.monitors.Unlock()
	for i, u := range r.monitorList {
		if u.ID == userID {
			r.monitorList = append(r.monitorList[:i], r.monitorList[i+1:]...)
			break
		}
	}
}

// CheckHost 检查是否是房主
func (r *Room) CheckHost(user *User) error {
	if r.GetHost().ID != user.ID {
		return fmt.Errorf("only host can do this")
	}
	return nil
}

// Broadcast 广播消息给所有用户
func (r *Room) Broadcast(cmd common.ServerCommand) {
	for _, user := range r.GetAllUsers() {
		user.Send(cmd)
	}
}

// BroadcastMonitors 广播给观察者
func (r *Room) BroadcastMonitors(cmd common.ServerCommand) {
	for _, user := range r.GetMonitors() {
		user.Send(cmd)
	}
}

// SendMessage 发送房间消息
func (r *Room) SendMessage(msg common.Message) {
	r.Broadcast(common.ServerCommand{
		Type:    common.ServerCmdMessage,
		Message: &msg,
	})
}

// OnUserLeave 用户离开房间
// 返回值：是否删除房间
func (r *Room) OnUserLeave(user *User) bool {
	r.SendMessage(common.Message{
		Type: common.MsgLeaveRoom,
		User: user.ID,
		Name: user.Name,
	})

	// 广播房间日志
	BroadcastRoomLog(r.ID.Value, fmt.Sprintf("玩家 %s(%d) 离开了房间", user.Name, user.ID))

	r.RemoveUser(user.ID)
	r.lateJoinMonitors.Delete(user.ID)
	user.SetRoom(nil)

	if r.GetHost().ID == user.ID {
		users := r.GetUsers()
		if len(users) == 0 {
			r.server.EmitPluginEventAsync(&plugin.EventData{
				Type:   plugin.EventRoomDestroy,
				Player: r.server.BuildPlayerInfo(user),
				Room:   r.server.BuildRoomInfo(r),
				Reason: strPtr("最后一名玩家离开"),
			})
			return true
		}
		newHost := users[rand.Intn(len(users))]
		oldHost := r.GetHost()
		r.SetHost(newHost)

		log.Printf("房间 `%s` 房主变更: %s(%d) -> %s(%d) (原房主离开)",
			r.ID.Value, oldHost.Name, oldHost.ID, newHost.Name, newHost.ID)

		BroadcastRoomLog(r.ID.Value, fmt.Sprintf("房主变更: %s(%d) -> %s(%d)", oldHost.Name, oldHost.ID, newHost.Name, newHost.ID))

		r.server.EmitPluginEventAsync(&plugin.EventData{
			Type:    plugin.EventRoomHostChange,
			Player:  r.server.BuildPlayerInfo(newHost),
			Room:    r.server.BuildRoomInfo(r),
			OldHost: r.server.BuildPlayerInfo(oldHost),
			NewHost: r.server.BuildPlayerInfo(newHost),
			Reason:  strPtr("原房主离开"),
		})

		r.SendMessage(common.Message{
			Type: common.MsgNewHost,
			User: newHost.ID,
		})
		newHost.Send(common.ServerCommand{
			Type:       common.ServerCmdChangeHost,
			ChangeHost: true,
		})
	}

	r.CheckAllReady()

	// 广播房间状态更新
	BroadcastRoomUpdate(r)

	return false
}

// ResetGameTime 重置游戏时间
func (r *Room) ResetGameTime() {
	for _, user := range r.GetUsers() {
		user.gameTime.Store(math.Float32bits(float32(math.Inf(-1))))
	}
}

// CheckAllReady 检查是否全部准备就绪
func (r *Room) CheckAllReady() {
	state := r.GetState()
	switch state {
	case InternalStateWaitForReady:
		// 只检查普通玩家，不包括观察者
		users := r.GetUsers()
		if len(users) == 0 {
			return
		}

		allReady := true
		for _, u := range users {
			if _, ok := r.started.Load(u.ID); !ok {
				allReady = false
				break
			}
		}
		if allReady {
			r.started = sync.Map{}
			r.results = sync.Map{}
			r.aborted = sync.Map{}

			host := r.GetHost()
			chart := r.GetChart()
			chartName := "未知谱面"
			if chart != nil {
				chartName = chart.Name
			}
			log.Printf("房间 `%s` 游戏开始 - 房主: %s(%d), 谱面: %s, 玩家数: %d",
				r.ID.Value, host.Name, host.ID, chartName, len(users))

			r.server.EmitPluginEventAsync(&plugin.EventData{
				Type: plugin.EventGameStart,
				Player: r.server.BuildPlayerInfo(host),
				Room:   r.server.BuildRoomInfo(r),
				Extra:  map[string]interface{}{"chart_name": chartName, "player_count": len(users)},
			})

			BroadcastRoomLog(r.ID.Value, fmt.Sprintf("游戏开始 - 谱面: %s, 玩家数: %d", chartName, len(users)))

			r.SendMessage(common.Message{Type: common.MsgStartPlaying})
			r.ResetGameTime()
			r.SetState(InternalStatePlaying)
			r.Broadcast(common.ServerCommand{
				Type:        common.ServerCmdChangeState,
				ChangeState: &common.RoomState{Type: common.RoomStatePlaying},
			})

			// 广播房间状态更新
			BroadcastRoomUpdate(r)

			// 开始回放录制
			if recorder := r.server.GetReplayRecorder(); recorder != nil {
				recorder.StartRecording(r)
			}
		}

	case InternalStatePlaying:
		users := r.GetUsers()
		if len(users) == 0 {
			return
		}

		allDone := true
		for _, u := range users {
			_, hasResult := r.results.Load(u.ID)
			_, hasAborted := r.aborted.Load(u.ID)
			if !hasResult && !hasAborted {
				allDone = false
				break
			}
		}
		if allDone {
			r.logGameEnd()

			r.server.EmitPluginEventAsync(&plugin.EventData{
				Type: plugin.EventGameEnd,
				Player: r.server.BuildPlayerInfo(r.GetHost()),
				Room:   r.server.BuildRoomInfo(r),
			})

			if recorder := r.server.GetReplayRecorder(); recorder != nil {
				recorder.StopRecording(r.ID.Value)
			}

			r.SendMessage(common.Message{Type: common.MsgGameEnd})

			// 清空游戏状态
			r.started = sync.Map{}
			r.results = sync.Map{}
			r.aborted = sync.Map{}

			r.SetState(InternalStateSelectChart)

			// 把本局通过 late join 进来的临时观察者提升为正式玩家
			r.PromoteLateJoiners()

			// 循环模式：切换房主
			if r.IsCycle() {
				r.CycleHost()
			}

			chart := r.GetChart()
			var chartID *int32
			if chart != nil {
				chartID = &chart.ID
			}
			r.Broadcast(common.ServerCommand{
				Type:        common.ServerCmdChangeState,
				ChangeState: &common.RoomState{Type: common.RoomStateSelectChart, ChartID: chartID},
			})

			// 广播房间状态更新
			BroadcastRoomUpdate(r)
		}
	}
}

// CycleHost 循环切换房主
func (r *Room) CycleHost() {
	users := r.GetUsers()
	if len(users) == 0 {
		return
	}

	oldHost := r.GetHost()
	var newHostIndex int
	for i, u := range users {
		if u.ID == oldHost.ID {
			newHostIndex = (i + 1) % len(users)
			break
		}
	}
	newHost := users[newHostIndex]
	r.SetHost(newHost)

	r.SendMessage(common.Message{
		Type: common.MsgNewHost,
		User: newHost.ID,
	})

	oldHost.Send(common.ServerCommand{
		Type:       common.ServerCmdChangeHost,
		ChangeHost: false,
	})
	newHost.Send(common.ServerCommand{
		Type:       common.ServerCmdChangeHost,
		ChangeHost: true,
	})

	// 广播房间状态更新
	BroadcastRoomUpdate(r)
}

// OnStateChange 状态变化时广播
func (r *Room) OnStateChange() {
	chart := r.GetChart()
	var chartID *int32
	if chart != nil {
		chartID = &chart.ID
	}
	r.Broadcast(common.ServerCommand{
		Type:        common.ServerCmdChangeState,
		ChangeState: &common.RoomState{Type: r.GetState().ToClientState(chartID).Type, ChartID: chartID},
	})

	// 广播房间状态更新
	BroadcastRoomUpdate(r)
}

// logGameEnd 输出游戏结束信息
func (r *Room) logGameEnd() {
	host := r.GetHost()
	chart := r.GetChart()
	chartName := "未知谱面"
	if chart != nil {
		chartName = chart.Name
	}

	// 收集所有玩家结果
	var results []string
	r.results.Range(func(key, value interface{}) bool {
		userID := key.(int32)
		record := value.(*Record)
		// 查找用户名
		userName := fmt.Sprintf("玩家%d", userID)
		for _, u := range r.GetAllUsers() {
			if u.ID == userID {
				userName = u.Name
				break
			}
		}
		results = append(results, fmt.Sprintf("%s(%d): 分数=%d, 准度=%.2f%%", userName, userID, record.Score, record.Accuracy))
		return true
	})

	// 收集放弃的玩家
	var aborted []string
	r.aborted.Range(func(key, value interface{}) bool {
		userID := key.(int32)
		// 查找用户名
		userName := fmt.Sprintf("玩家%d", userID)
		for _, u := range r.GetAllUsers() {
			if u.ID == userID {
				userName = u.Name
				break
			}
		}
		aborted = append(aborted, fmt.Sprintf("%s(%d)", userName, userID))
		return true
	})

	logMsg := fmt.Sprintf("房间 `%s` 游玩结束 - 房主: %s(%d), 谱面: %s", r.ID.Value, host.Name, host.ID, chartName)
	if len(results) > 0 {
		logMsg += fmt.Sprintf(" | 成绩: %v", results)
	}
	if len(aborted) > 0 {
		logMsg += fmt.Sprintf(" | 放弃: %v", aborted)
	}
	log.Printf(logMsg)
}

func (r *Room) GetMaxUsers() int {
	return int(r.maxUsers.Load())
}

func (r *Room) SetMaxUsers(n int) {
	if n < 2 {
		n = 2
	}
	if n > 64 {
		n = 64
	}
	r.maxUsers.Store(int32(n))
}

func (r *Room) IsContest() bool {
	return r.contest.Load()
}

func (r *Room) SetContest(contest bool) {
	r.contest.Store(contest)
}

func (r *Room) Disband(reason string) {
	r.Broadcast(common.ServerCommand{
		Type: common.ServerCmdMessage,
		Message: &common.Message{
			Type:    common.MsgChat,
			User:    -1,
			Content: "房间已被解散: " + reason,
		},
	})

	r.GetUsers()
	r.SetLive(false)
	r.SetState(InternalStateSelectChart)
}

// PromoteLateJoiners 把本局通过 late join 加入的临时观察者提升为正式玩家。
// 仅在游戏结束、状态切回 SelectChart 之后调用。
// 容量已满则保持观察者身份继续留在房间，等下一次再尝试。
//
// 客户端通知策略：只发 OnJoinRoom{Monitor:false} 覆盖原有 user 条目。
// 不发 MsgLeaveRoom/MsgJoinRoom，避免触发 Phira 客户端的"被踢出"分支造成闪退。
func (r *Room) PromoteLateJoiners() {
	// 收集所有 late join 标记（避免在 Range 中持锁修改 monitor/user 列表）
	var candidates []int32
	r.lateJoinMonitors.Range(func(key, _ interface{}) bool {
		candidates = append(candidates, key.(int32))
		return true
	})
	if len(candidates) == 0 {
		return
	}

	log.Printf("[LATE-JOIN] PromoteLateJoiners 开始: room=%s candidates=%v",
		r.ID.Value, candidates)

	maxUsers := r.GetMaxUsers()
	promoted := 0

	for _, uid := range candidates {
		// 标记无条件清除：要么提升成功，要么放弃本次提升
		r.lateJoinMonitors.Delete(uid)

		// 在 monitorList 中查找
		var target *User
		r.monitors.RLock()
		for _, u := range r.monitorList {
			if u != nil && u.ID == uid {
				target = u
				break
			}
		}
		r.monitors.RUnlock()

		if target == nil {
			log.Printf("[LATE-JOIN] 跳过 uid=%d，已不在 monitorList（可能已离开）", uid)
			continue
		}

		// 容量检查
		r.users.Lock()
		if len(r.userList) >= maxUsers {
			r.users.Unlock()
			log.Printf("[LATE-JOIN] 房间 `%s` 已满 (%d/%d)，late joiner %s(%d) 保持观察者身份",
				r.ID.Value, len(r.userList), maxUsers, target.Name, target.ID)
			BroadcastRoomLog(r.ID.Value,
				fmt.Sprintf("房间已满，late joiner %s(%d) 继续观察",
					target.Name, target.ID))
			continue
		}
		r.userList = append(r.userList, target)
		r.users.Unlock()

		// 从 monitorList 移除
		r.monitors.Lock()
		for i, u := range r.monitorList {
			if u != nil && u.ID == uid {
				r.monitorList = append(r.monitorList[:i], r.monitorList[i+1:]...)
				break
			}
		}
		r.monitors.Unlock()

		target.SetMonitor(false)
		promoted++

		log.Printf("[LATE-JOIN] %s(%d) 在房间 `%s` 已提升为正式玩家（服务端状态）",
			target.Name, target.ID, r.ID.Value)

		// 客户端通知：只发 OnJoinRoom{Monitor:false} 覆盖现有条目
		log.Printf("[LATE-JOIN] 广播 OnJoinRoom{ID=%d Name=%q Monitor=false}",
			target.ID, target.Name)
		r.Broadcast(common.ServerCommand{
			Type: common.ServerCmdOnJoinRoom,
			OnJoinRoomUser: &common.UserInfo{
				ID:      target.ID,
				Name:    target.Name,
				Monitor: false,
			},
		})

		BroadcastRoomLog(r.ID.Value,
			fmt.Sprintf("late joiner %s(%d) 已转为正式玩家",
				target.Name, target.ID))
	}

	log.Printf("[LATE-JOIN] PromoteLateJoiners 完成: room=%s promoted=%d",
		r.ID.Value, promoted)

	if promoted > 0 {
		BroadcastRoomUpdate(r)
	}
}

func (r *Room) SyncLateJoinState(s *Session) {
	chart := r.GetChart()
	var chartID int32
	var chartName string
	if chart != nil {
		chartID = chart.ID
		chartName = chart.Name
	}

	log.Printf("[LATE-JOIN] SyncLateJoinState 开始: room=%s user=%s(%d) chartID=%d chartName=%q",
		r.ID.Value, s.User.Name, s.User.ID, chartID, chartName)

	// 1. ChangeState -> Playing
	log.Printf("[LATE-JOIN] [1/4] 发送 ChangeState{Type=Playing, ChartID=%d} 给 %s(%d)",
		chartID, s.User.Name, s.User.ID)
	if err := s.Send(common.ServerCommand{
		Type: common.ServerCmdChangeState,
		ChangeState: &common.RoomState{
			Type:    common.RoomStatePlaying,
			ChartID: &chartID,
		},
	}); err != nil {
		log.Printf("[LATE-JOIN] [1/4] ChangeState 发送失败: %v", err)
		return
	}

	// 2. MsgStartPlaying
	log.Printf("[LATE-JOIN] [2/4] 发送 Message{Type=StartPlaying, User=-1, Content=%q}",
		"游戏正在进行中 - 谱面: "+chartName)
	if err := s.Send(common.ServerCommand{
		Type: common.ServerCmdMessage,
		Message: &common.Message{
			Type:    common.MsgStartPlaying,
			User:    -1,
			Content: "游戏正在进行中 - 谱面: " + chartName,
		},
	}); err != nil {
		log.Printf("[LATE-JOIN] [2/4] StartPlaying 发送失败: %v", err)
		return
	}

	// 3. 已结算玩家成绩
	resultsCount := 0
	r.results.Range(func(key, value interface{}) bool {
		playerID := key.(int32)
		record := value.(*Record)
		resultsCount++
		log.Printf("[LATE-JOIN] [3/4] 发送 Message{Type=Played, User=%d, Score=%d, Acc=%.4f, FullCombo=%v}",
			playerID, record.Score, record.Accuracy, record.FullCombo)
		if err := s.Send(common.ServerCommand{
			Type: common.ServerCmdMessage,
			Message: &common.Message{
				Type:      common.MsgPlayed,
				User:      playerID,
				Score:     record.Score,
				Accuracy:  record.Accuracy,
				FullCombo: record.FullCombo,
			},
		}); err != nil {
			log.Printf("[LATE-JOIN] [3/4] Played 发送失败: %v", err)
			return false
		}
		return true
	})
	if resultsCount == 0 {
		log.Printf("[LATE-JOIN] [3/4] 无已结算玩家")
	}

	// 4. 放弃的玩家
	abortedCount := 0
	r.aborted.Range(func(key, value interface{}) bool {
		playerID := key.(int32)
		abortedCount++
		log.Printf("[LATE-JOIN] [4/4] 发送 Message{Type=Abort, User=%d, Content=%q}",
			playerID, "已放弃")
		if err := s.Send(common.ServerCommand{
			Type: common.ServerCmdMessage,
			Message: &common.Message{
				Type:    common.MsgAbort,
				User:    playerID,
				Content: "已放弃",
			},
		}); err != nil {
			log.Printf("[LATE-JOIN] [4/4] Abort 发送失败: %v", err)
			return false
		}
		return true
	})
	if abortedCount == 0 {
		log.Printf("[LATE-JOIN] [4/4] 无放弃玩家")
	}

	log.Printf("[LATE-JOIN] SyncLateJoinState 完成: room=%s user=%s(%d) results=%d aborted=%d",
		r.ID.Value, s.User.Name, s.User.ID, resultsCount, abortedCount)
}
