А, понял — ты хочешь прогнать всё «по-взрослому»: две реплики, Redis pub/sub, presence, cross-instance доставка WebSocket **плюс** новый список диалогов. Вот полный сценарий, который задействует всю инфру.

## Как устроена инфра (что во что играет)
- **postgres** (`:5431`) — источник истины, там таблицы `messages` и `conversations`.
- **redis** (`:6380`) — live-слой: pub/sub между репликами + presence (кто на какой реплике online).
- **app** (`:8084`, `INSTANCE_ID=app-1`) и **app-2** (`:8085`, `INSTANCE_ID=app-2`) — две реплики за общим Redis.
- **prometheus** (`:9090`) / **grafana** (`:3000`) — метрики.

Ключевой смысл: получатель висит на WebSocket одной реплики, отправитель шлёт REST на **другую** реплику. Redis presence подскажет, где сидит получатель, и сообщение доедет через pub/sub. Заодно обе стороны появятся в `conversations`.

## Сценарий вручную (cross-instance)

**1. Поднять всё с чистой БД:**
```bash
docker compose down -v && docker compose up -d --build
docker compose ps   # убедиться что postgres/redis/app/app-2 healthy
```

**2. Получатель (user 42) подключается по WS к реплике app-2 (:8085):**
```bash
# нужен websocat (brew install websocat)
websocat "ws://localhost:8085/ws" -H "X-User-ID: 42"
```
Оставь это окно открытым — сюда прилетит live-событие.

**3. В другом окне отправитель (user 7) шлёт REST на app-1 (:8084):**
```bash
curl -s -X POST http://localhost:8084/dialog/42/send \
  -H 'Content-Type: application/json' \
  -H 'X-User-ID: 7' \
  -d '{"text":"привет через redis"}' | jq
```
→ В окне websocat появится `message.new`. Это значит: app-1 сохранил сообщение → посмотрел в Redis presence → увидел, что 42 сидит на app-2 → опубликовал в `ws:instance:app-2` → app-2 доставил. Вся цепочка задействована.

**4. Проверить новый список диалогов (обе реплики читают из общей БД):**
```bash
# список диалогов отправителя — спросим у app-1
curl -s http://localhost:8084/conversations -H 'X-User-ID: 7'  | jq
# список диалогов получателя — спросим у ДРУГОЙ реплики app-2
curl -s http://localhost:8085/conversations -H 'X-User-ID: 42' | jq
```
Оба увидят диалог с последним сообщением — потому что `conversations` в общей БД, а fan-out on write записал по строке каждому.

## Автотест (уже есть в репозитории)
`test/ws_test.py` делает ровно этот cross-instance сценарий (WS на одной реплике, REST на другой):
```bash
pip install websocket-client requests
BASE_URL_1=ws://localhost:8084 \
BASE_URL_2=ws://localhost:8085 \
HTTP_URL_1=http://localhost:8084 \
python3 test/ws_test.py
```
Он проверяет только `message.new`, но не трогает новый `/conversations`.

## Что можно проверить в Redis (по желанию)
```bash
# presence-ключи (кто online и на какой реплике)
docker exec -it dialogs-redis redis-cli KEYS 'presence:*'
docker exec -it dialogs-redis redis-cli GET presence:42   # -> "app-2"
```

## Метрики (что вся инфра реально работала)
Открой `http://localhost:9090` и глянь:
- `redis_publish_total`, `redis_subscriber_messages_total` — доказательство, что доставка шла через Redis, а не локально.
- `websocket_connections_active`, `message_delivery_latency_seconds`.

---

Хочешь — в **Act Mode** могу:
1. дописать в `test/ws_test.py` (или отдельный `demo.sh`) проверку, что после доставки у обоих участников появляется запись в `/conversations` — тогда один запуск гоняет всю инфру целиком;
2. и/или добавить в README раздел «End-to-end прогон всей инфраструктуры».

Скажи, что из этого сделать, и переключи меня в **Act Mode**.