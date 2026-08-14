#!/usr/bin/env python3
"""Интеграционный тест WebSocket-доставки между двумя репликами dialog-svc.

Запускает WebSocket-клиента на BASE_URL_2, отправляет сообщение через REST
на HTTP_URL_1 и проверяет, что получил событие message.new.

Требования: Python 3.8+, websocket-client, requests.
"""
import json
import os
import random
import sys
import time
from threading import Thread

import requests
import websocket

BASE_URL_1 = os.getenv("BASE_URL_1", "ws://localhost:8080")
BASE_URL_2 = os.getenv("BASE_URL_2", "ws://localhost:8081")
HTTP_URL_1 = os.getenv("HTTP_URL_1", "http://localhost:8080")


def main() -> int:
    sender_id = random.randint(1, 1_000_000_000_000)
    receiver_id = random.randint(1, 1_000_000_000_000)
    print(f"sender={sender_id} receiver={receiver_id}")

    received = []

    def on_message(ws, message):
        received.append(message)
        ws.close()

    def on_error(ws, error):
        print(f"ws error: {error}")

    ws_url = f"{BASE_URL_2}/ws"
    ws = websocket.WebSocketApp(
        ws_url,
        header=[f"X-User-ID: {receiver_id}"],
        on_message=on_message,
        on_error=on_error,
    )

    ws_thread = Thread(target=ws.run_forever, daemon=True)
    ws_thread.start()
    time.sleep(1)

    resp = requests.post(
        f"{HTTP_URL_1}/dialog/{receiver_id}/send",
        headers={
            "Content-Type": "application/json",
            "X-User-ID": str(sender_id),
            "X-Request-ID": "ws-test-1",
        },
        json={"text": "hello from websocket test"},
    )
    print(json.dumps(resp.json(), indent=2, ensure_ascii=False))

    ws_thread.join(timeout=5)

    if not received:
        print("FAIL: no websocket message received")
        return 1

    msg = json.loads(received[0])
    if msg.get("type") == "message.new":
        print("PASS: received message.new event")
        print(json.dumps(msg, indent=2, ensure_ascii=False))
        return 0

    print("FAIL: unexpected event type")
    print(json.dumps(msg, indent=2, ensure_ascii=False))
    return 1


if __name__ == "__main__":
    sys.exit(main())
