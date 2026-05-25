#!/usr/bin/env python3
"""
Discord / Webhook 通知插件
监听游戏事件并通过 HTTP POST 发送到 Webhook URL
环境变量: PLUGIN_WEBHOOK_URL=你的Webhook地址
"""

import sys
import json
import os
import http.client
import urllib.parse

WEBHOOK_URL = os.environ.get("PLUGIN_WEBHOOK_URL", "")


def send_webhook(content: str) -> None:
    if not WEBHOOK_URL:
        return
    try:
        parsed = urllib.parse.urlparse(WEBHOOK_URL)
        conn = http.client.HTTPSConnection(parsed.netloc, timeout=5)
        body = json.dumps({"content": content})
        conn.request("POST", parsed.path + ("?" + parsed.query if parsed.query else ""),
                     body=body, headers={"Content-Type": "application/json"})
        conn.getresponse()
        conn.close()
    except Exception:
        pass


def handle_event(event: dict) -> dict | None:
    t = event.get("type", "")

    if t == "player.post_login":
        player = event.get("player", {})
        send_webhook(f"**{player.get('name')}** (ID:{player.get('id')}) 登录了服务器")

    elif t == "room.post_create":
        host = event.get("player", {})
        room = event.get("room", {})
        send_webhook(f"🏠 **{host.get('name')}** 创建了房间 `{room.get('id')}`")

    elif t == "game.start":
        room = event.get("room", {})
        chart = room.get("chart_name", "未知谱面")
        players = ", ".join(p["name"] for p in room.get("players", []))
        send_webhook(f"🎮 房间 `{room.get('id')}` 开始游玩 **{chart}** | 玩家: {players}")

    elif t == "game.end":
        room = event.get("room", {})
        send_webhook(f"🏁 房间 `{room.get('id')}` 游玩结束")

    elif t == "player.played":
        result = event.get("result", {})
        msg = (f"📊 **{result.get('player_name')}** "
               f"得分: {result.get('score')} | "
               f"准度: {result.get('accuracy', 0):.2f}% | "
               f"{'✅ FC' if result.get('full_combo') else ''}")
        send_webhook(msg)

    return None


def main():
    reader = json.JSONDecoder()
    buffer = ""

    while True:
        try:
            line = sys.stdin.readline()
            if not line:
                break
            buffer += line
            try:
                event, idx = reader.raw_decode(buffer)
                buffer = buffer[idx:].lstrip()
            except json.JSONDecodeError:
                continue

            if event.get("type") == "heartbeat":
                sys.stdout.write(json.dumps({"allow": True}) + "\n")
                sys.stdout.flush()
                continue

            resp = handle_event(event)
            if resp is None:
                resp = {"allow": True}
            sys.stdout.write(json.dumps(resp) + "\n")
            sys.stdout.flush()

        except (EOFError, KeyboardInterrupt):
            break
        except Exception as e:
            err = {"allow": True, "error": str(e)}
            sys.stdout.write(json.dumps(err) + "\n")
            sys.stdout.flush()


if __name__ == "__main__":
    main()