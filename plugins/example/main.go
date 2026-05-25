package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"

	"phira-mp/server/plugin"
)

func main() {
	boot := plugin.NewPluginBoot("example_plugin", "1.0.0", handleEvent)

	if err := boot.Run(); err != nil {
		log.Printf("[example_plugin] 运行错误: %v", err)
		os.Exit(1)
	}
}

func handleEvent(event *plugin.EventData) *plugin.PluginResponse {
	switch event.Type {
	case plugin.EventServerStart:
		log.Printf("[example_plugin] 服务器已启动!")
		return &plugin.PluginResponse{Allow: true, Data: map[string]interface{}{"msg": "hello"}}

	case plugin.EventPlayerPostLogin:
		player := event.Player
		log.Printf("[example_plugin] 玩家登录: %s(%d)", player.Name, player.ID)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventRoomPostCreate:
		host := event.Player
		room := event.Room
		log.Printf("[example_plugin] 房间创建: %s | 房主: %s(%d)", room.ID, host.Name, host.ID)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventPlayerPostJoinRoom:
		player := event.Player
		room := event.Room
		log.Printf("[example_plugin] 玩家加入: %s(%d) -> 房间 %s", player.Name, player.ID, room.ID)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventPlayerLeaveRoom:
		player := event.Player
		if event.Room != nil {
			log.Printf("[example_plugin] 玩家离开: %s(%d) 离开房间 %s", player.Name, player.ID, event.Room.ID)
		}
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventRoomChat:
		chat := event.Chat
		log.Printf("[example_plugin] 聊天: [%s] %s: %s", chat.RoomID, chat.SenderName, chat.Content)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventGameStart:
		room := event.Room
		log.Printf("[example_plugin] 游戏开始: 房间 %s | 谱面: %s | 玩家: %d 人",
			room.ID, room.ChartName, len(room.Players))
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventGameEnd:
		room := event.Room
		log.Printf("[example_plugin] 游戏结束: 房间 %s", room.ID)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventPlayerPlayed:
		result := event.Result
		log.Printf("[example_plugin] 玩家成绩: %s(%d) | 分数: %d | 准度: %.2f%% | FC: %v",
			result.PlayerName, result.PlayerID, result.Score, result.Accuracy, result.FullCombo)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventGameAbort:
		abort := event.Abort
		log.Printf("[example_plugin] 玩家放弃: %s(%d) 在房间 %s", abort.PlayerName, abort.PlayerID, abort.RoomID)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventServerStop:
		log.Printf("[example_plugin] 服务器正在关闭...")
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventRoomLockChange:
		locked := false
		if v, ok := event.Extra["locked"].(bool); ok {
			locked = v
		}
		state := "解锁"
		if locked {
			state = "锁定"
		}
		log.Printf("[example_plugin] 房间 %s 已%s", event.Room.ID, state)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventRoomCycleChange:
		cycle := false
		if v, ok := event.Extra["cycle"].(bool); ok {
			cycle = v
		}
		state := "关闭"
		if cycle {
			state = "开启"
		}
		log.Printf("[example_plugin] 房间 %s 循环模式已%s", event.Room.ID, state)
		return &plugin.PluginResponse{Allow: true}

	case plugin.EventRoomHostChange:
		log.Printf("[example_plugin] 房间 %s 房主变更: %s(%d) -> %s(%d)",
			event.Room.ID, event.OldHost.Name, event.OldHost.ID, event.NewHost.Name, event.NewHost.ID)
		return &plugin.PluginResponse{Allow: true}

	default:
		data, _ := json.MarshalIndent(event, "  ", "  ")
		log.Printf("[example_plugin] 未处理事件: %s\n%s", event.Type, string(data))
		return &plugin.PluginResponse{Allow: true}
	}

	_ = fmt.Sprintf
}