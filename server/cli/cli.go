package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

type PluginAccess interface {
	PluginList() []string
	PluginReload(name string) error
	PluginUnload(name string) error
}

type ServerAccess interface {
	GetAllRooms() []interface{}
	GetAllUsers() []interface{}
	KickUser(userID int32) error
	BanUser(userID int32) error
	UnbanUser(userID int32) error
	BanRoomUser(roomID string, userID int32) error
	UnbanRoomUser(roomID string, userID int32) error
	Broadcast(msg string) error
	RoomSay(roomID string, msg string) error
	DisbandRoom(roomID string) error
	SetMaxUsers(roomID string, maxUsers int) error
	SetReplayEnabled(enabled bool)
	SetRoomCreationEnabled(enabled bool)
	IsReplayEnabled() bool
	IsRoomCreationEnabled() bool
	SaveAdminData() error
	GetStats() map[string]interface{}
	Stop()

	PluginAccess() PluginAccess
}

type CommandSystem struct {
	server  ServerAccess
	running bool
	stopCh  chan struct{}
}

func NewCommandSystem(server ServerAccess) *CommandSystem {
	return &CommandSystem{
		server: server,
		stopCh: make(chan struct{}),
	}
}

func (cs *CommandSystem) Execute(input string) {
	input = strings.TrimSpace(input)
	if input == "" {
		return
	}

	parts := strings.Fields(input)
	if len(parts) == 0 {
		return
	}

	switch parts[0] {
	case "help":
		cs.printHelp()
	case "rooms":
		fmt.Printf("房间数: %d\n", len(cs.server.GetAllRooms()))
	case "users":
		fmt.Printf("用户数: %d\n", len(cs.server.GetAllUsers()))
	case "kick":
		if len(parts) < 2 {
			fmt.Println("用法: kick <id>")
			return
		}
		var id int32
		fmt.Sscanf(parts[1], "%d", &id)
		if err := cs.server.KickUser(id); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("已踢出用户 %d\n", id)
		}
	case "ban":
		if len(parts) < 2 {
			fmt.Println("用法: ban <id>")
			return
		}
		var id int32
		fmt.Sscanf(parts[1], "%d", &id)
		if err := cs.server.BanUser(id); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("已封禁用户 %d\n", id)
		}
	case "unban":
		if len(parts) < 2 {
			fmt.Println("用法: unban <id>")
			return
		}
		var id int32
		fmt.Sscanf(parts[1], "%d", &id)
		if err := cs.server.UnbanUser(id); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("已解封用户 %d\n", id)
		}
	case "banroom":
		if len(parts) < 3 {
			fmt.Println("用法: banroom <roomid> <id>")
			return
		}
		var id int32
		fmt.Sscanf(parts[2], "%d", &id)
		if err := cs.server.BanRoomUser(parts[1], id); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("已在房间 %s 封禁用户 %d\n", parts[1], id)
		}
	case "unbanroom":
		if len(parts) < 3 {
			fmt.Println("用法: unbanroom <roomid> <id>")
			return
		}
		var id int32
		fmt.Sscanf(parts[2], "%d", &id)
		if err := cs.server.UnbanRoomUser(parts[1], id); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("已在房间 %s 解封用户 %d\n", parts[1], id)
		}
	case "broadcast", "say":
		msg := strings.Join(parts[1:], " ")
		if msg == "" {
			fmt.Println("用法: broadcast <msg>")
			return
		}
		if err := cs.server.Broadcast(msg); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Println("广播已发送")
		}
	case "roomsay":
		if len(parts) < 3 {
			fmt.Println("用法: roomsay <roomid> <msg>")
			return
		}
		msg := strings.Join(parts[2:], " ")
		if err := cs.server.RoomSay(parts[1], msg); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("已发送到房间 %s\n", parts[1])
		}
	case "disband":
		if len(parts) < 2 {
			fmt.Println("用法: disband <roomid>")
			return
		}
		if err := cs.server.DisbandRoom(parts[1]); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("房间 %s 已解散\n", parts[1])
		}
	case "maxusers":
		if len(parts) < 3 {
			fmt.Println("用法: maxusers <roomid> <n>")
			return
		}
		var n int
		fmt.Sscanf(parts[2], "%d", &n)
		if err := cs.server.SetMaxUsers(parts[1], n); err != nil {
			fmt.Printf("失败: %v\n", err)
		} else {
			fmt.Printf("房间 %s 最大玩家数已设为 %d\n", parts[1], n)
		}
	case "replay":
		if len(parts) < 2 {
			fmt.Printf("回放录制: %s\n", boolStr(cs.server.IsReplayEnabled()))
			return
		}
		enabled := strings.EqualFold(parts[1], "on") || parts[1] == "1"
		cs.server.SetReplayEnabled(enabled)
		fmt.Printf("回放录制已%s\n", boolStr(enabled))
	case "roomcreation":
		if len(parts) < 2 {
			fmt.Printf("房间创建: %s\n", boolStr(cs.server.IsRoomCreationEnabled()))
			return
		}
		enabled := strings.EqualFold(parts[1], "on") || parts[1] == "1"
		cs.server.SetRoomCreationEnabled(enabled)
		fmt.Printf("房间创建已%s\n", boolStr(enabled))
	case "save":
		if err := cs.server.SaveAdminData(); err != nil {
			fmt.Printf("保存失败: %v\n", err)
		} else {
			fmt.Println("管理员数据已保存")
		}
	case "stats":
		stats := cs.server.GetStats()
		fmt.Printf("会话: %v, 用户: %v, 房间: %v\n", stats["sessions"], stats["users"], stats["rooms"])
	case "stop":
		fmt.Println("正在关闭服务器...")
		cs.server.Stop()
		os.Exit(0)
	case "plugins":
		pa := cs.server.PluginAccess()
		if pa == nil {
			fmt.Println("插件系统未启用")
		} else {
			list := pa.PluginList()
			if len(list) == 0 {
				fmt.Println("没有已加载的插件")
			} else {
				fmt.Printf("已加载 %d 个插件: %s\n", len(list), strings.Join(list, ", "))
			}
		}
	case "preload":
		parts = parts[1:]
		fallthrough
	case "plugin":
		if len(parts) < 2 {
			pa := cs.server.PluginAccess()
			if pa == nil {
				fmt.Println("插件系统未启用")
				return
			}
			list := pa.PluginList()
			if len(list) == 0 {
				fmt.Println("没有已加载的插件")
			} else {
				fmt.Printf("已加载 %d 个插件: %s\n", len(list), strings.Join(list, ", "))
			}
			fmt.Println("用法: plugin reload <name> | plugin unload <name>")
			return
		}
		pa := cs.server.PluginAccess()
		if pa == nil {
			fmt.Println("插件系统未启用")
			return
		}
		switch parts[1] {
		case "reload":
			if len(parts) < 3 {
				fmt.Println("用法: plugin reload <name>")
				return
			}
			if err := pa.PluginReload(parts[2]); err != nil {
				fmt.Printf("重新加载失败: %v\n", err)
			} else {
				fmt.Printf("插件 %s 已重新加载\n", parts[2])
			}
		case "unload":
			if len(parts) < 3 {
				fmt.Println("用法: plugin unload <name>")
				return
			}
			if err := pa.PluginUnload(parts[2]); err != nil {
				fmt.Printf("卸载失败: %v\n", err)
			} else {
				fmt.Printf("插件 %s 已卸载\n", parts[2])
			}
		default:
			fmt.Printf("未知插件命令: %s\n", parts[1])
		}
	default:
		fmt.Printf("未知命令: %s (输入 'help' 查看帮助)\n", parts[0])
	}
}

func (cs *CommandSystem) printHelp() {
	fmt.Println("可用命令:")
	fmt.Println("  rooms              列出房间数")
	fmt.Println("  users              列出用户数")
	fmt.Println("  kick <id>          踢出用户")
	fmt.Println("  ban <id>           封禁用户")
	fmt.Println("  unban <id>         解封用户")
	fmt.Println("  banroom <r> <id>   在房间内封禁用户")
	fmt.Println("  unbanroom <r> <id> 在房间内解封用户")
	fmt.Println("  broadcast <msg>    向所有房间广播消息")
	fmt.Println("  say <msg>          同上")
	fmt.Println("  roomsay <r> <msg>  向指定房间发送消息")
	fmt.Println("  disband <r>        解散房间")
	fmt.Println("  maxusers <r> <n>   设置房间最大玩家数")
	fmt.Println("  replay [on|off]    设置回放录制开关")
	fmt.Println("  roomcreation [on|off] 设置房间创建开关")
	fmt.Println("  save               保存管理员数据")
	fmt.Println("  stats              查看服务器统计")
	fmt.Println("  stop               停止服务器")
	fmt.Println("  plugins            列出已加载插件")
	fmt.Println("  plugin reload <n>  重新加载指定插件")
	fmt.Println("  plugin unload <n>  卸载指定插件")
	fmt.Println("  help               显示此帮助")
}

func (cs *CommandSystem) Start() {
	cs.running = true
	go cs.inputLoop()
}

func (cs *CommandSystem) Stop() {
	cs.running = false
	close(cs.stopCh)
}

func (cs *CommandSystem) inputLoop() {
	reader := bufio.NewReader(os.Stdin)
	fmt.Println("PhiraMP 管理控制台已启动。输入 'help' 查看命令。")

	for cs.running {
		fmt.Print("> ")
		input, err := reader.ReadString('\n')
		if err != nil {
			if cs.running {
				fmt.Printf("读取输入错误: %v\n", err)
			}
			break
		}
		input = strings.TrimSpace(input)
		if input != "" {
			cs.Execute(input)
		}
	}
}

func boolStr(b bool) string {
	if b {
		return "开启"
	}
	return "关闭"
}