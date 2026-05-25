# PhiraMP 插件系统指南

## 架构概览

```
客户端 ──WebSocket──▶ phira-mp 主进程
                        │
                        ├── EventBus (事件总线)
                        │   ├── player.pre_authenticate (可取消)
                        │   ├── player.post_login
                        │   ├── room.pre_create (可取消)
                        │   ├── room.post_create
                        │   ├── game.require_start (可取消)
                        │   ├── game.start / game.end
                        │   ├── player.played / game.abort
                        │   └── room.chat (可取消)
                        │
                        ├── PluginManager
                        │   ├── Plugin A (Go binary)    ◀ stdin/stdout JSON
                        │   ├── Plugin B (Python)       ◀ stdin/stdout JSON
                        │   └── Plugin C (任何语言)      ◀ stdin/stdout JSON
                        │
                        └── CLI
                            ├── plugins           列表
                            ├── plugin reload     重载
                            └── plugin unload     卸载
```

**关键特性：**
- 进程隔离：插件崩溃不影响主进程
- 多语言：任何语言都能写插件，只需读写 stdin/stdout JSON
- 可取消事件：插件可以拦截并取消敏感操作（认证、创建房间、开始游戏）
- 热重载：运行时加载/卸载/重载插件

---

## 处理链说明

### 取消类事件（同步执行，等待所有插件响应）

插件响应 `cancel: true` → 操作被拒绝，reason 返回给客户端。

```
客户端发起操作
    │
    ▼
主进程检查权限/状态
    │
    ▼
EventBus.Publish(event) ── 顺序发送给所有订阅插件 ──▶
    │                    并行等待所有响应（3秒超时）
    ▼
任一插件返回 {cancel: true}?
    ├─ Yes → 拒绝操作，返回 reason 给客户端
    └─ No  → 继续执行
    │
    ▼
操作执行
    │
    ▼
EventBus.PublishAsync(post_event) ── 异步通知（不阻塞）
    │
    ▼
返回结果给客户端
```

**可取消事件列表：**

| 事件类型 | 触发时机 | 可取消 | 取消效果 |
|---------|---------|:---:|------|
| player.pre_authenticate | 用户认证时 | ✅ | 拒绝连接 |
| room.pre_create | 创建房间时 | ✅ | 拒绝创建 |
| player.pre_join_room | 加入房间时 | ✅ | 拒绝加入 |
| room.pre_select_chart | 选择谱面时 | ✅ | 拒绝选谱 |
| game.require_start | 请求开始游戏 | ✅ | 拒绝开始 |
| room.chat | 发送聊天 | ✅ | 过滤消息 |

### 通知类事件（异步执行，不阻塞）

```
操作执行完成
    │
    ▼
EventBus.PublishAsync(event) ── goroutine 异步发送 ──▶ 所有订阅插件
    │   (不等待响应)
    ▼
主进程继续执行
```

**通知事件列表：**

| 事件类型 | 触发时机 |
|---------|---------|
| player.post_login | 认证成功后 |
| player.disconnect | 连接断开 |
| player.session_timeout | 挂起超时 |
| room.post_create | 房间创建后 |
| room.destroy | 房间销毁 |
| room.host_change | 房主变更 |
| room.lock_change | 锁房/解锁 |
| room.cycle_change | 循环模式变更 |
| room.post_select_chart | 选谱后 |
| player.post_join_room | 加入房间后 |
| player.leave_room | 离开房间 |
| player.ready | 玩家准备 |
| player.cancel_ready | 玩家取消准备 |
| game.start | 游戏开始 |
| game.end | 游戏结束 |
| game.abort | 玩家放弃 |
| player.played | 玩家完成游玩 |
| server.start | 服务器启动 |
| server.stop | 服务器停止 |
| server.config_changed | 配置变更 |

---

## 快速开始

### 1. 启用插件系统

编辑 `server_config.yml`：

```yaml
plugins_enabled: true
plugin_dir: "plugins"
plugin_list: ["example_plugin"]   # 空数组=加载全部插件
plugin_max_restarts: 3
```

或通过命令行：

```bash
phira-mp-server --plugin-dir ./my_plugins --config server_config.yml
```

### 2. 创建插件

每个插件是一个独立目录，包含 `manifest.json` 和可执行文件。

```
plugins/
└── my_plugin/
	├── manifest.json
	└── main.py          (或 main.go, main.rs, plugin.sh...)
```

#### manifest.json 格式

```json
{
  "name": "my_plugin",
  "version": "1.0.0",
  "description": "我的第一个插件",
  "executable": "main.py",
  "args": [],
  "auto_start": true
}
```

### 3. 编写插件 (Python)

```python
#!/usr/bin/env python3
import sys, json

def handle_event(event: dict) -> dict:
    event_type = event.get("type")

    if event_type == "player.post_login":
        player = event.get("player", {})
        print(f"玩家 {player['name']} 登录了!", file=sys.stderr)

    elif event_type == "room.pre_create":
        # 阻止房间创建
        return {"cancel": True, "reason": "服务器维护中，禁止创建房间"}

    elif event_type == "game.end":
        room = event.get("room", {})
        # 异步通知 Discord 等
        print(f"房间 {room['id']} 游戏结束", file=sys.stderr)

    return {"allow": True}


def main():
    decoder = json.JSONDecoder()
    buffer = ""
    while True:
        line = sys.stdin.readline()
        if not line:
            break
        buffer += line
        try:
            event, idx = decoder.raw_decode(buffer)
            buffer = buffer[idx:].lstrip()
        except json.JSONDecodeError:
            continue

        if event.get("type") == "heartbeat":
            sys.stdout.write('{"allow":true}\n')
            sys.stdout.flush()
            continue

        resp = handle_event(event)
        sys.stdout.write(json.dumps(resp) + "\n")
        sys.stdout.flush()

if __name__ == "__main__":
    main()
```

### 4. 编写插件 (Go)

```go
package main

import "phira-mp/server/plugin"

func main() {
    boot := plugin.NewPluginBoot("my_plugin", "1.0.0", handler)
    boot.Run()
}

func handler(e *plugin.EventData) *plugin.PluginResponse {
    switch e.Type {
    case plugin.EventPlayerPostLogin:
        // 处理登录事件
    case plugin.EventRoomPreCreate:
        return &plugin.PluginResponse{Cancel: true, Reason: sptr("停服中")}
    }
    return &plugin.PluginResponse{Allow: true}
}

func sptr(s string) *string { return &s }
```

Go 插件 `go.mod`：

```
module phira-mp-plugins/my_plugin
go 1.21
require phira-mp v0.0.0
replace phira-mp => ../../
```

### 5. 编写插件 (Node.js / TypeScript)

```javascript
#!/usr/bin/env node
const readline = require('readline');

const rl = readline.createInterface({ input: process.stdin });

rl.on('line', (line) => {
    const event = JSON.parse(line);

    if (event.type === 'heartbeat') {
        console.log(JSON.stringify({ allow: true }));
        return;
    }

    if (event.type === 'player.post_login') {
        console.error(`[my-plugin] ${event.player.name} logged in`);
    }

    console.log(JSON.stringify({ allow: true }));
});
```

---

## 完整事件 Schema 参考

### EventData

```typescript
interface EventData {
  type: EventType;        // 事件类型字符串

  player?: PlayerInfo;    // 触发事件的玩家
  room?: RoomInfo;        // 相关房间

  old_host?: PlayerInfo;  // 房主变更: 旧房主
  new_host?: PlayerInfo;  // 房主变更: 新房主

  chat?: ChatMessage;     // 聊天事件
  result?: GameResult;    // 玩家成绩
  abort?: GameAbort;      // 玩家放弃

  reason?: string;        // 原因描述
  extra?: Record<string, any>;  // 额外数据
}
```

### PlayerInfo

```typescript
interface PlayerInfo {
  id: number;
  name: string;
  is_host?: boolean;
  is_monitor?: boolean;
  is_ready?: boolean;
  is_banned?: boolean;
  room_id?: string;
}
```

### RoomInfo

```typescript
interface RoomInfo {
  id: string;
  host_id: number;
  host_name: string;
  state: "select_chart" | "wait_for_ready" | "playing";
  live: boolean;
  locked: boolean;
  cycle: boolean;
  contest: boolean;
  max_users: number;
  chart_id?: number;
  chart_name?: string;
  players: PlayerInfo[];
  monitors: PlayerInfo[];
}
```

### ChatMessage

```typescript
interface ChatMessage {
  sender_id: number;
  sender_name: string;
  content: string;
  room_id: string;
}
```

### GameResult

```typescript
interface GameResult {
  player_id: number;
  player_name: string;
  score: number;
  accuracy: number;
  full_combo: boolean;
  miss: number;
  max_combo: number;
}
```

### GameAbort

```typescript
interface GameAbort {
  player_id: number;
  player_name: string;
  room_id: string;
}
```

### PluginResponse

```typescript
interface PluginResponse {
  event_type: string;
  allow?: boolean;      // 默认 true
  cancel?: boolean;     // 是否取消此事件
  reason?: string;      // 取消原因
  error?: string;       // 插件错误
  data?: Record<string, any>;  // 附加数据
}
```

---

## CLI 命令

| 命令 | 说明 |
|------|------|
| `plugins` | 列出已加载的插件及其健康状态 |
| `plugin reload <name>` | 热重载指定插件 |
| `plugin unload <name>` | 热卸载指定插件 |

---

## 常见用例

### 反作弊插件

```python
if event_type == "player.played":
    result = event["result"]
    if result["score"] > 20000000:  # 不可能的分数
        return {"cancel": True, "reason": "检测到异常分数"}
```

### 自动封禁插件

```python
import time
violations = {}

if event_type == "game.abort":
    uid = event["player"]["id"]
    violations[uid] = violations.get(uid, 0) + 1
    if violations[uid] >= 5:
        # 频繁放弃 → 封禁
        print(f"封禁用户 {uid}", file=sys.stderr)
```

### Webhook 通知插件

```python
import urllib.request

if event_type == "game.start":
    body = json.dumps({"content": f"游戏开始! 房间 {event['room']['id']}"})
    urllib.request.urlopen(urllib.request.Request(
        "https://discord.com/api/webhooks/...",
        data=body.encode(), headers={"Content-Type": "application/json"}
    ))
```

### 白名单插件

```python
WHITELIST = {1001, 1002, 1003}

if event_type == "player.pre_authenticate":
    pid = event["player"]["id"]
    if pid not in WHITELIST:
        return {"cancel": True, "reason": "不在白名单中"}
```

### 聊天过滤器

```python
BLOCKED_WORDS = ["脏话1", "脏话2"]

if event_type == "room.chat":
    content = event["chat"]["content"]
    for word in BLOCKED_WORDS:
        if word in content:
            return {"cancel": True, "reason": "消息包含不当内容"}
```

---

## 调试

### 查看插件 stderr

插件进程的 stderr 会自动输出到主进程日志，前缀为 `[Plugin:<name>]`：

```
[Plugin:example_plugin] 玩家 小明(1001) 登录了
[Plugin:example_plugin] 房间创建: ABC123 | 房主: 小明(1001)
[Plugin:discord_notifier] 发送 Webhook 通知...
```

### 插件未加载

检查：
1. `plugins_enabled: true` 在配置中
2. 插件目录下存在 `manifest.json`
3. `executable` 文件存在且可执行
4. 插件名在 `plugin_list` 中（如果非空）

---

## 与 Java 版 jphira-mp 的对比

| 特性 | gphira-mp (本实现) | jphira-mp (Java) |
|------|:---:|:---:|
| 隔离方式 | 进程隔离 (stdin/stdout) | 类加载器隔离 |
| 多语言支持 | ✅ 任意语言 | ❌ 仅 Java |
| 崩溃隔离 | ✅ 完全隔离 | ❌ 类加载器异常可能影响 JVM |
| 热加载 | ✅ 启动/停止/重载 | ⚠️ 需框架支持 |
| 事件系统 | 24 种事件 | 25+ 种事件 |
| 可取消事件 | 6 种 | 多种 |
| 传输协议 | JSON (stdin/stdout) | Java 方法调用 |