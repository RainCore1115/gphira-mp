package plugin

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
)

type EventType string

const (
	EventPluginRegister EventType = "plugin.register"

	EventPlayerPreAuthenticate EventType = "player.pre_authenticate"
	EventPlayerPostLogin       EventType = "player.post_login"
	EventPlayerDisconnect      EventType = "player.disconnect"
	EventPlayerSessionTimeout  EventType = "player.session_timeout"

	EventRoomPreCreate  EventType = "room.pre_create"
	EventRoomPostCreate EventType = "room.post_create"
	EventRoomDestroy    EventType = "room.destroy"
	EventRoomHostChange EventType = "room.host_change"
	EventRoomLockChange EventType = "room.lock_change"
	EventRoomCycleChange EventType = "room.cycle_change"

	EventRoomPreSelectChart  EventType = "room.pre_select_chart"
	EventRoomPostSelectChart EventType = "room.post_select_chart"

	EventPlayerPreJoinRoom  EventType = "player.pre_join_room"
	EventPlayerPostJoinRoom EventType = "player.post_join_room"
	EventPlayerLeaveRoom    EventType = "player.leave_room"

	EventGameRequireStart EventType = "game.require_start"
	EventGameStart        EventType = "game.start"
	EventGamePlayingStart EventType = "game.playing_start"
	EventGameEnd          EventType = "game.end"
	EventGameAbort        EventType = "game.abort"

	EventPlayerReady      EventType = "player.ready"
	EventPlayerCancelReady EventType = "player.cancel_ready"
	EventPlayerPlayed     EventType = "player.played"

	EventRoomChat EventType = "room.chat"

	EventServerStart   EventType = "server.start"
	EventServerStop    EventType = "server.stop"
	EventConfigChanged EventType = "server.config_changed"
)

type PlayerInfo struct {
	ID       int32  `json:"id"`
	Name     string `json:"name"`
	IsHost   bool   `json:"is_host,omitempty"`
	IsMonitor bool  `json:"is_monitor,omitempty"`
	IsReady   bool   `json:"is_ready,omitempty"`
	IsBanned  bool   `json:"is_banned,omitempty"`
	RoomID    string `json:"room_id,omitempty"`
}

type RoomInfo struct {
	ID       string `json:"id"`
	HostID   int32  `json:"host_id"`
	HostName string `json:"host_name"`
	State    string `json:"state"`
	Live     bool   `json:"live"`
	Locked   bool   `json:"locked"`
	Cycle    bool   `json:"cycle"`
	Contest  bool   `json:"contest"`
	MaxUsers int    `json:"max_users"`

	ChartID   int32  `json:"chart_id,omitempty"`
	ChartName string `json:"chart_name,omitempty"`

	Players  []PlayerInfo `json:"players"`
	Monitors []PlayerInfo `json:"monitors"`
}

type ChatMessage struct {
	SenderID   int32  `json:"sender_id"`
	SenderName string `json:"sender_name"`
	Content    string `json:"content"`
	RoomID     string `json:"room_id"`
}

type GameResult struct {
	PlayerID   int32   `json:"player_id"`
	PlayerName string  `json:"player_name"`
	Score      int32   `json:"score"`
	Accuracy   float32 `json:"accuracy"`
	FullCombo  bool    `json:"full_combo"`
	Miss       int32   `json:"miss"`
	MaxCombo   int32   `json:"max_combo"`
}

type GameAbort struct {
	PlayerID   int32  `json:"player_id"`
	PlayerName string `json:"player_name"`
	RoomID     string `json:"room_id"`
}

type EventData struct {
	Type EventType `json:"type"`

	Player *PlayerInfo `json:"player,omitempty"`
	Room   *RoomInfo   `json:"room,omitempty"`

	OldHost *PlayerInfo `json:"old_host,omitempty"`
	NewHost *PlayerInfo `json:"new_host,omitempty"`

	Chat    *ChatMessage `json:"chat,omitempty"`
	Result  *GameResult  `json:"result,omitempty"`
	Abort   *GameAbort   `json:"abort,omitempty"`

	Reason *string `json:"reason,omitempty"`

	Extra map[string]interface{} `json:"extra,omitempty"`
}

type PluginResponse struct {
	EventType EventType `json:"event_type"`

	Allow  bool    `json:"allow"`
	Cancel bool    `json:"cancel"`
	Reason *string `json:"reason,omitempty"`

	Error *string `json:"error,omitempty"`

	Data map[string]interface{} `json:"data,omitempty"`
}

type RegisterRequest struct {
	Type EventType `json:"type"`

	PluginName    string      `json:"plugin_name"`
	PluginVersion string      `json:"plugin_version"`
	Subscriptions []EventType `json:"subscriptions"`

	Extra map[string]interface{} `json:"extra,omitempty"`
}

type RegisterResponse struct {
	Success bool    `json:"success"`
	Error   *string `json:"error,omitempty"`

	ServerName    string `json:"server_name"`
	ServerVersion string `json:"server_version"`
}

type MessageReader struct {
	decoder *json.Decoder
}

func NewMessageReader(r io.Reader) *MessageReader {
	return &MessageReader{decoder: json.NewDecoder(r)}
}

func (r *MessageReader) ReadEvent() (*EventData, error) {
	var event EventData
	if err := r.decoder.Decode(&event); err != nil {
		return nil, fmt.Errorf("读取事件失败: %w", err)
	}
	return &event, nil
}

func (r *MessageReader) ReadRegister() (*RegisterRequest, error) {
	var req RegisterRequest
	if err := r.decoder.Decode(&req); err != nil {
		return nil, fmt.Errorf("读取注册请求失败: %w", err)
	}
	return &req, nil
}

type MessageWriter struct {
	encoder *json.Encoder
}

func NewMessageWriter(w io.Writer) *MessageWriter {
	return &MessageWriter{encoder: json.NewEncoder(w)}
}

func (w *MessageWriter) WriteEvent(event *EventData) error {
	if err := w.encoder.Encode(event); err != nil {
		return fmt.Errorf("写入事件失败: %w", err)
	}
	return nil
}

func (w *MessageWriter) WriteResponse(resp *PluginResponse) error {
	return w.encoder.Encode(resp)
}

func (w *MessageWriter) WriteRegisterRequest(req *RegisterRequest) error {
	return w.encoder.Encode(req)
}

func (w *MessageWriter) WriteRegisterResponse(resp *RegisterResponse) error {
	return w.encoder.Encode(resp)
}

func (e *EventData) ToJSON() string {
	data, _ := json.Marshal(e)
	return string(data)
}

var PluginHeartbeatInterval = 5 * time.Second
var PluginResponseTimeout = 3 * time.Second