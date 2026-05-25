package server

import (
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"

	"phira-mp/common"
	"phira-mp/server/plugin"

	"github.com/google/uuid"
)

type Server struct {
	config atomic.Value

	sessions sync.Map
	users    sync.Map
	rooms    sync.Map

	listener net.Listener

	httpServer     *HTTPServer
	replayRecorder *ReplayRecorder
	ipBlacklist    *IPBlacklist

	shareUploader *ShareStationUploader

	pluginManager *plugin.PluginManager
}

func NewServer(config ServerConfig) *Server {
	PhiraAPIHost = config.GetPhiraAPIEndpoint()
	if config.OutboundProxy != "" {
		log.Printf("使用出站代理: %s", config.OutboundProxy)
	}

	s := &Server{}
	s.config.Store(config)

	httpConfig := HTTPConfig{
		Enabled:       config.HTTPService,
		Port:          config.HTTPPort,
		AdminToken:    config.AdminToken,
		AdminDataPath: config.AdminDataPath,
	}

	s.httpServer = NewHTTPServer(s, httpConfig)
	s.replayRecorder = NewReplayRecorder(s.httpServer)

	if config.IPBlacklistEnabled {
		maxFails := config.IPBlacklistMaxFails
		banMin := config.IPBlacklistBanMinutes
		if maxFails <= 0 {
			maxFails = 10
		}
		if banMin <= 0 {
			banMin = 15
		}
		s.ipBlacklist = NewIPBlacklist(maxFails, banMin)
	}

	if config.ReplayAutoUpload && config.ShareStationToken != "" {
		s.shareUploader = NewShareStationUploader(config)
	}

	if config.PluginsEnabled {
		pluginCfg := plugin.ManagerConfig{
			PluginDir:   config.PluginDir,
			Enabled:     config.PluginList,
			MaxRestarts: config.PluginMaxRestarts,
			HistorySize: 1000,
		}
		if pluginCfg.PluginDir == "" {
			pluginCfg.PluginDir = "plugins"
		}
		if pluginCfg.MaxRestarts <= 0 {
			pluginCfg.MaxRestarts = 3
		}
		s.pluginManager = plugin.NewPluginManager(pluginCfg, s)
		if err := s.pluginManager.StartAll(); err != nil {
			log.Printf("插件系统启动失败: %v", err)
		}
	}

	return s
}

func (s *Server) Config() ServerConfig {
	return s.config.Load().(ServerConfig)
}

func (s *Server) OnConfigChanged(oldCfg, newCfg ServerConfig) {
	s.config.Store(newCfg)
	if newCfg.GetPhiraAPIEndpoint() != PhiraAPIHost {
		PhiraAPIHost = newCfg.GetPhiraAPIEndpoint()
		log.Printf("Phira API 端点已更新: %s", PhiraAPIHost)
	}
	log.Printf("配置已热重载")
}

func (s *Server) Start(address string) error {
	if err := s.httpServer.Start(); err != nil {
		return fmt.Errorf("启动HTTP服务失败: %w", err)
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	s.listener = listener

	log.Printf("服务器正在监听 %s", address)

	for {
		conn, err := listener.Accept()
		if err != nil {
			if opErr, ok := err.(*net.OpError); ok && !opErr.Temporary() {
				log.Printf("服务器监听已关闭")
				return nil
			}
			log.Printf("接受连接错误: %v", err)
			continue
		}

		if s.ipBlacklist != nil && s.ipBlacklist.IsBlockedConn(conn) {
			log.Printf("拒绝被封禁IP的连接: %s", conn.RemoteAddr())
			conn.Close()
			continue
		}

		go s.handleConnection(conn)
	}
}

func (s *Server) Stop() {
	if s.httpServer != nil {
		s.httpServer.Stop()
	}

	if s.replayRecorder != nil {
		s.replayRecorder.StopAllRecordings()
	}

	if s.ipBlacklist != nil {
		s.ipBlacklist.Stop()
	}

	if s.pluginManager != nil {
		s.pluginManager.StopAll()
	}

	if s.listener != nil {
		s.listener.Close()
	}

	s.sessions.Range(func(key, value interface{}) bool {
		if session, ok := value.(*Session); ok {
			session.Stop()
		}
		return true
	})
}

func (s *Server) handleConnection(conn net.Conn) {
	cfg := s.Config()

	if cfg.TCPProxyProtocol {
		info, _, err := ParseProxyProtocol(conn, nil)
		if err == nil && info != nil && info.SourceIP != nil {
			conn = NewProxyConn(conn, info)
			log.Printf("[PROXY] 解析到真实IP: %s", info.SourceIP.String())
		}
	}

	stream, err := common.NewServerStream(conn)
	if err != nil {
		log.Printf("创建流失败: %v", err)
		conn.Close()
		return
	}

	id := uuid.New()

	session := NewSession(id, stream, s)
	s.sessions.Store(id, session)

	log.Printf("新连接来自 %s (ID: %s, 版本: %d)", conn.RemoteAddr(), id, stream.Version())

	session.Start()
}

func (s *Server) RemoveSession(id uuid.UUID) {
	s.sessions.Delete(id)
	log.Printf("会话已移除: %s", id)
}

func (s *Server) GetSession(id uuid.UUID) *Session {
	if val, ok := s.sessions.Load(id); ok {
		return val.(*Session)
	}
	return nil
}

func (s *Server) AddUser(user *User) {
	s.users.Store(user.ID, user)
	log.Printf("用户已添加: %d (%s)", user.ID, user.Name)
}

func (s *Server) RemoveUser(id int32) {
	s.users.Delete(id)
	log.Printf("用户已移除: %d", id)
}

func (s *Server) GetUser(id int32) *User {
	if val, ok := s.users.Load(id); ok {
		return val.(*User)
	}
	return nil
}

func (s *Server) AddRoom(room *Room) {
	s.rooms.Store(room.ID, room)
	host := room.GetHost()
	log.Printf("玩家 %s(%d) 创建了房间 %s", host.Name, host.ID, room.ID.Value)
}

func (s *Server) RemoveRoom(id common.RoomId, reason string) {
	s.rooms.Delete(id)
	if reason != "" {
		log.Printf("房间已移除: %s (原因: %s)", id.Value, reason)
	} else {
		log.Printf("房间已移除: %s", id.Value)
	}
}

func (s *Server) GetRoom(id common.RoomId) *Room {
	if val, ok := s.rooms.Load(id); ok {
		return val.(*Room)
	}
	return nil
}

func (s *Server) GetRoomByValue(value string) *Room {
	var found *Room
	s.rooms.Range(func(key, _ interface{}) bool {
		if room, ok := key.(common.RoomId); ok {
			if room.Value == value {
				found = s.GetRoom(room)
				return false
			}
		}
		return true
	})
	return found
}

func (s *Server) GetAllRooms() []*Room {
	var rooms []*Room
	s.rooms.Range(func(key, value interface{}) bool {
		if room, ok := value.(*Room); ok {
			rooms = append(rooms, room)
		}
		return true
	})
	return rooms
}

func (s *Server) GetAllUsers() []*User {
	var users []*User
	s.users.Range(func(key, value interface{}) bool {
		if user, ok := value.(*User); ok {
			users = append(users, user)
		}
		return true
	})
	return users
}

func (s *Server) GetStats() map[string]interface{} {
	sessionCount := 0
	s.sessions.Range(func(_, _ interface{}) bool {
		sessionCount++
		return true
	})

	userCount := 0
	s.users.Range(func(_, _ interface{}) bool {
		userCount++
		return true
	})

	roomCount := 0
	s.rooms.Range(func(_, _ interface{}) bool {
		roomCount++
		return true
	})

	return map[string]interface{}{
		"sessions": sessionCount,
		"users":    userCount,
		"rooms":    roomCount,
	}
}

func (s *Server) PrintStats() {
	stats := s.GetStats()
	log.Printf("服务器统计 - 会话数: %d, 用户数: %d, 房间数: %d",
		stats["sessions"], stats["users"], stats["rooms"])
}

func (s *Server) IsDebugEnabled() bool {
	return s.Config().IsDebugEnabled()
}

func (s *Server) GetHTTPServer() *HTTPServer {
	return s.httpServer
}

func (s *Server) GetReplayRecorder() *ReplayRecorder {
	return s.replayRecorder
}

func (s *Server) IsRoomCreationEnabled() bool {
	if s.httpServer != nil {
		return s.httpServer.IsRoomCreationEnabled()
	}
	return true
}

func (s *Server) IsUserBanned(userID int32) bool {
	if s.httpServer != nil && s.httpServer.adminData != nil {
		return s.httpServer.adminData.IsUserBanned(userID)
	}
	return false
}

func (s *Server) IsUserBannedFromRoom(userID int32, roomID string) bool {
	if s.httpServer != nil && s.httpServer.adminData != nil {
		return s.httpServer.adminData.IsUserBannedFromRoom(userID, roomID)
	}
	return false
}

func (s *Server) KickUser(userID int32) error {
	user := s.GetUser(userID)
	if user == nil {
		return fmt.Errorf("用户 %d 未找到", userID)
	}

	room := user.GetRoom()
	if room != nil {
		room.RemoveUser(user.ID)
	}
	session := user.GetSession()
	if session != nil {
		session.Stop()
	}
	s.RemoveUser(userID)
	return nil
}

func (s *Server) BanUser(userID int32) error {
	if s.httpServer == nil || s.httpServer.adminData == nil {
		return fmt.Errorf("HTTP服务未启用")
	}
	s.httpServer.adminData.BanUser(userID, true)
	s.httpServer.saveAdminData()
	return nil
}

func (s *Server) UnbanUser(userID int32) error {
	if s.httpServer == nil || s.httpServer.adminData == nil {
		return fmt.Errorf("HTTP服务未启用")
	}
	s.httpServer.adminData.BanUser(userID, false)
	s.httpServer.saveAdminData()
	return nil
}

func (s *Server) BanRoomUser(roomID string, userID int32) error {
	if s.httpServer == nil || s.httpServer.adminData == nil {
		return fmt.Errorf("HTTP服务未启用")
	}
	s.httpServer.adminData.BanUserFromRoom(userID, roomID, true)
	s.httpServer.saveAdminData()
	return nil
}

func (s *Server) UnbanRoomUser(roomID string, userID int32) error {
	if s.httpServer == nil || s.httpServer.adminData == nil {
		return fmt.Errorf("HTTP服务未启用")
	}
	s.httpServer.adminData.BanUserFromRoom(userID, roomID, false)
	s.httpServer.saveAdminData()
	return nil
}

func (s *Server) Broadcast(msg string) error {
	var lastErr error
	s.rooms.Range(func(key, value interface{}) bool {
		if room, ok := value.(*Room); ok {
			room.SendMessage(common.Message{
				Type:    common.MsgChat,
				User:    -1,
				Content: "[系统广播] " + msg,
			})
		}
		return true
	})
	return lastErr
}

func (s *Server) RoomSay(roomID string, msg string) error {
	s.rooms.Range(func(key, value interface{}) bool {
		if room, ok := value.(*Room); ok {
			if room.ID.Value == roomID || strings.HasPrefix(room.ID.Value, roomID) {
				room.SendMessage(common.Message{
					Type:    common.MsgChat,
					User:    -1,
					Content: "[系统] " + msg,
				})
				return false
			}
		}
		return true
	})
	return nil
}

func (s *Server) DisbandRoom(roomID string) error {
	var target *Room
	s.rooms.Range(func(key, value interface{}) bool {
		if room, ok := value.(*Room); ok {
			if room.ID.Value == roomID || strings.HasPrefix(room.ID.Value, roomID) {
				target = room
				return false
			}
		}
		return true
	})

	if target == nil {
		return fmt.Errorf("房间 %s 未找到", roomID)
	}

	target.Disband("管理员强制解散")
	s.RemoveRoom(target.ID, "管理员强制解散")
	return nil
}

func (s *Server) SetMaxUsers(roomID string, maxUsers int) error {
	var target *Room
	s.rooms.Range(func(key, value interface{}) bool {
		if room, ok := value.(*Room); ok {
			if room.ID.Value == roomID || strings.HasPrefix(room.ID.Value, roomID) {
				target = room
				return false
			}
		}
		return true
	})

	if target == nil {
		return fmt.Errorf("房间 %s 未找到", roomID)
	}

	target.SetMaxUsers(maxUsers)
	return nil
}

func (s *Server) SetReplayEnabled(enabled bool) {
	if s.httpServer != nil {
		s.httpServer.SetReplayEnabled(enabled)
	}
}

func (s *Server) SetRoomCreationEnabled(enabled bool) {
	if s.httpServer != nil {
		s.httpServer.SetRoomCreationEnabled(enabled)
	}
}

func (s *Server) IsReplayEnabled() bool {
	if s.httpServer != nil {
		return s.httpServer.IsReplayEnabled()
	}
	return false
}

func (s *Server) SaveAdminData() error {
	if s.httpServer != nil {
		s.httpServer.saveAdminData()
	}
	return nil
}

func (s *Server) GetIPBlacklist() *IPBlacklist {
	return s.ipBlacklist
}

func (s *Server) GetShareUploader() *ShareStationUploader {
	return s.shareUploader
}

func (s *Server) GetContestRooms() []*Room {
	var rooms []*Room
	s.rooms.Range(func(key, value interface{}) bool {
		if room, ok := value.(*Room); ok {
			if room.IsContest() {
				rooms = append(rooms, room)
			}
		}
		return true
	})
	return rooms
}

func (s *Server) PluginManager() *plugin.PluginManager {
	return s.pluginManager
}

func (s *Server) EmitPluginEvent(event *plugin.EventData) *plugin.PublishResult {
	if s.pluginManager == nil {
		return &plugin.PublishResult{Allow: true, Event: event}
	}
	return s.pluginManager.Bus().Publish(event)
}

func (s *Server) EmitPluginEventAsync(event *plugin.EventData) {
	if s.pluginManager != nil {
		s.pluginManager.Bus().PublishAsync(event)
	}
}

func (s *Server) BuildPlayerInfo(user *User) *plugin.PlayerInfo {
	info := &plugin.PlayerInfo{
		ID:   user.ID,
		Name: user.Name,
	}
	if room := user.GetRoom(); room != nil {
		info.RoomID = room.ID.Value
		info.IsHost = room.GetHost().ID == user.ID
		info.IsMonitor = user.IsMonitor()
	}
	return info
}

func (s *Server) BuildRoomInfo(room *Room) *plugin.RoomInfo {
	host := room.GetHost()
	info := &plugin.RoomInfo{
		ID:       room.ID.Value,
		HostID:   host.ID,
		HostName: host.Name,
		State:    plugin.RoomInfoStateToString(int(room.GetState())),
		Live:     room.IsLive(),
		Locked:   room.IsLocked(),
		Cycle:    room.IsCycle(),
		Contest:  room.IsContest(),
		MaxUsers: room.GetMaxUsers(),
	}

	chart := room.GetChart()
	if chart != nil {
		info.ChartID = chart.ID
		info.ChartName = chart.Name
	}

	players := room.GetUsers()
	monitors := room.GetMonitors()

	info.Players = make([]plugin.PlayerInfo, len(players))
	for i, u := range players {
		info.Players[i] = *s.BuildPlayerInfo(u)
	}

	info.Monitors = make([]plugin.PlayerInfo, len(monitors))
	for i, u := range monitors {
		info.Monitors[i] = *s.BuildPlayerInfo(u)
	}

	return info
}