package server

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
)

type Lang string

const (
	LangZHCN Lang = "zh-CN"
	LangENUS Lang = "en-US"
)

type LocaleBundle struct {
	mu       sync.RWMutex
	lang     Lang
	bundles  map[Lang]map[string]string
	fallback Lang
}

type BundleFile struct {
	Locale    string            `json:"locale"`
	Messages  map[string]string `json:"messages"`
}

func NewDefaultBundle() *LocaleBundle {
	b := &LocaleBundle{
		lang:     LangZHCN,
		bundles:  make(map[Lang]map[string]string),
		fallback: LangENUS,
	}
	b.loadBuiltinBundles()
	return b
}

func (b *LocaleBundle) SetLang(lang Lang) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.bundles[lang]; ok {
		b.lang = lang
	}
}

func (b *LocaleBundle) GetLang() Lang {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.lang
}

func (b *LocaleBundle) T(key string, args ...string) string {
	b.mu.RLock()
	defer b.mu.RUnlock()

	msg := b.lookup(b.lang, key)
	if msg == "" {
		msg = b.lookup(b.fallback, key)
	}
	if msg == "" {
		msg = key
	}

	for i := 0; i+1 < len(args); i += 2 {
		msg = strings.ReplaceAll(msg, "{"+args[i]+"}", args[i+1])
	}

	return msg
}

func (b *LocaleBundle) lookup(lang Lang, key string) string {
	if bundle, ok := b.bundles[lang]; ok {
		if msg, ok := bundle[key]; ok {
			return msg
		}
	}
	return ""
}

func (b *LocaleBundle) LoadFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var file BundleFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	switch file.Locale {
	case "zh-CN":
		b.bundles[LangZHCN] = file.Messages
	case "en-US":
		b.bundles[LangENUS] = file.Messages
	}

	return nil
}

func (b *LocaleBundle) loadBuiltinBundles() {
	b.bundles[LangZHCN] = map[string]string{
		"server.started":            "服务器已启动 (TCP: {host}:{port}, HTTP: {http_port})",
		"server.stopping":           "正在关闭服务器...",
		"server.stopped":            "服务器已停止",
		"config.reloaded":           "配置已热重载",
		"config.load_failed":        "加载配置失败: {error}",
		"config.using_default":      "使用默认配置",
		"connection.new":            "新连接来自 {addr}",
		"connection.closed":         "连接已关闭: {id}",
		"session.removed":           "会话已移除: {id}",
		"auth.success":              "认证成功: {name}({id})",
		"auth.failed":               "认证失败: {reason}",
		"auth.blocked":              "IP {ip} 因多次认证失败被封禁",
		"room.created":              "{name}({id}) 创建了房间 {room}",
		"room.destroyed":            "房间已移除: {room}",
		"room.joined":               "{name}({id}) 加入了房间 {room}",
		"room.left":                 "{name}({id}) 离开了房间 {room}",
		"room.chart_selected":       "选择了谱面: {chart}({cid})",
		"room.request_start":        "请求开始游戏",
		"room.game_start":           "游戏开始!",
		"room.game_end":             "游戏结束",
		"room.game_abort":           "游戏中止",
		"room.player_ready":         "{name} 已准备",
		"room.player_cancel_ready":  "{name} 取消了准备",
		"room.player_played":        "{name} 上传了成绩",
		"room.player_aborted":       "{name} 放弃了游戏",
		"room.chat":                 "[{room}] {name}: {msg}",
		"room.broadcast":            "[广播] {msg}",
		"cmd.help":                  "可用命令: help, rooms, users, user <id>, kick <id>, ban <id>, unban <id>, banlist, banroom <roomid> <id>, unbanroom <roomid> <id>, broadcast <msg>, roomsay <roomid> <msg>, maxusers <roomid> <n>, disband <roomid>, replay <on|off>, roomcreation <on|off>, approve <id> <ssid_prefix>, deny <id>, pending, stop, save, stats",
		"cmd.rooms":                 "房间列表 ({count}个):",
		"cmd.rooms.item":            "  {room} | {state} | 主机: {host} | 玩家: {players}/{max} | 锁: {lock} | 循环: {cycle}",
		"cmd.users":                 "用户列表 ({count}个):",
		"cmd.users.item":            "  {id} {name} | 语言: {lang} | 游玩时间: {time}s",
		"cmd.user.not_found":        "用户 {id} 未找到",
		"cmd.kick.success":          "已将用户 {id} 踢出",
		"cmd.kick.fail":             "踢出用户 {id} 失败: {error}",
		"cmd.ban.success":           "已封禁用户 {id}",
		"cmd.ban.fail":              "封禁用户 {id} 失败",
		"cmd.unban.success":         "已解封用户 {id}",
		"cmd.unban.fail":            "解封用户 {id} 失败",
		"cmd.banlist.empty":         "封禁列表为空",
		"cmd.banlist.item":          "  {id} | 封禁时间: {time}",
		"cmd.banroom.success":       "已在房间 {room} 封禁用户 {id}",
		"cmd.unbanroom.success":     "已在房间 {room} 解封用户 {id}",
		"cmd.broadcast.sent":        "广播已发送",
		"cmd.roomsay.sent":          "已发送到房间 {room}",
		"cmd.maxusers.set":          "房间 {room} 最大玩家数已设为 {n}",
		"cmd.disband.success":       "房间 {room} 已解散",
		"cmd.replay.set":            "回放录制已{status}",
		"cmd.roomcreation.set":      "房间创建已{status}",
		"cmd.saved":                 "管理员数据已保存",
		"cmd.contests":              "比赛房间列表 ({count}个):",
		"cmd.contest.item":          "  {room} | 白名单: {whitelist}",
		"cmd.approval.not_found":    "未找到待审批用户 {id}",
		"cmd.approval.approved":     "已通过用户 {id} (SSID前缀: {prefix})",
		"cmd.approval.denied":       "已拒绝用户 {id}",
		"cmd.approval.pending_list": "待审批用户 ({count}个):",
		"cmd.approval.pending_item": "  {id}",
		"replay.auto_upload":        "回放已自动上传: {url}",
		"replay.auto_upload_fail":   "回放自动上传失败: {error}",
	}

	b.bundles[LangENUS] = map[string]string{
		"server.started":            "Server started (TCP: {host}:{port}, HTTP: {http_port})",
		"server.stopping":           "Shutting down server...",
		"server.stopped":            "Server stopped",
		"config.reloaded":           "Configuration hot-reloaded",
		"config.load_failed":        "Failed to load config: {error}",
		"config.using_default":      "Using default configuration",
		"connection.new":            "New connection from {addr}",
		"connection.closed":         "Connection closed: {id}",
		"session.removed":           "Session removed: {id}",
		"auth.success":              "Authenticated: {name}({id})",
		"auth.failed":               "Authentication failed: {reason}",
		"auth.blocked":              "IP {ip} blocked for too many failed auth attempts",
		"room.created":              "{name}({id}) created room {room}",
		"room.destroyed":            "Room removed: {room}",
		"room.joined":               "{name}({id}) joined room {room}",
		"room.left":                 "{name}({id}) left room {room}",
		"room.chart_selected":       "Chart selected: {chart}({cid})",
		"room.request_start":        "Game start requested",
		"room.game_start":           "Game started!",
		"room.game_end":             "Game ended",
		"room.game_abort":           "Game aborted",
		"room.player_ready":         "{name} is ready",
		"room.player_cancel_ready":  "{name} cancelled ready",
		"room.player_played":        "{name} uploaded results",
		"room.player_aborted":       "{name} aborted",
		"room.chat":                 "[{room}] {name}: {msg}",
		"room.broadcast":            "[Broadcast] {msg}",
		"cmd.help":                  "Available commands: help, rooms, users, user <id>, kick <id>, ban <id>, unban <id>, banlist, banroom <roomid> <id>, unbanroom <roomid> <id>, broadcast <msg>, roomsay <roomid> <msg>, maxusers <roomid> <n>, disband <roomid>, replay <on|off>, roomcreation <on|off>, approve <id> <ssid_prefix>, deny <id>, pending, stop, save, stats",
		"cmd.rooms":                 "Room list ({count}):",
		"cmd.rooms.item":            "  {room} | {state} | Host: {host} | Players: {players}/{max} | Lock: {lock} | Cycle: {cycle}",
		"cmd.users":                 "User list ({count}):",
		"cmd.users.item":            "  {id} {name} | Lang: {lang} | Playtime: {time}s",
		"cmd.user.not_found":        "User {id} not found",
		"cmd.kick.success":          "Kicked user {id}",
		"cmd.kick.fail":             "Failed to kick user {id}: {error}",
		"cmd.ban.success":           "Banned user {id}",
		"cmd.ban.fail":              "Failed to ban user {id}",
		"cmd.unban.success":         "Unbanned user {id}",
		"cmd.unban.fail":            "Failed to unban user {id}",
		"cmd.banlist.empty":         "Ban list is empty",
		"cmd.banlist.item":          "  {id} | Banned at: {time}",
		"cmd.banroom.success":       "Banned user {id} from room {room}",
		"cmd.unbanroom.success":     "Unbanned user {id} from room {room}",
		"cmd.broadcast.sent":        "Broadcast sent",
		"cmd.roomsay.sent":          "Sent to room {room}",
		"cmd.maxusers.set":          "Room {room} max users set to {n}",
		"cmd.disband.success":       "Room {room} disbanded",
		"cmd.replay.set":            "Replay recording {status}",
		"cmd.roomcreation.set":      "Room creation {status}",
		"cmd.saved":                 "Admin data saved",
		"cmd.contests":              "Contest rooms ({count}):",
		"cmd.contest.item":          "  {room} | Whitelist: {whitelist}",
		"cmd.approval.not_found":    "Pending user {id} not found",
		"cmd.approval.approved":     "Approved user {id} (SSID prefix: {prefix})",
		"cmd.approval.denied":       "Denied user {id}",
		"cmd.approval.pending_list": "Pending users ({count}):",
		"cmd.approval.pending_item": "  {id}",
		"replay.auto_upload":        "Replay auto-uploaded: {url}",
		"replay.auto_upload_fail":   "Replay auto-upload failed: {error}",
	}
}

var globalBundle = NewDefaultBundle()

func T(key string, args ...string) string {
	return globalBundle.T(key, args...)
}

func SetLang(lang Lang) {
	globalBundle.SetLang(lang)
}

func GetLang() Lang {
	return globalBundle.GetLang()
}