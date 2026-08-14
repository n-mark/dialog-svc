# dialog-svc

Сервис **диалогов** для учебного проекта OTUS Highload. Был выделен из монолита (`https://github.com/n-mark/highload/tree/homework8`) в рамках ДЗ «Разделение монолита на сервисы»: монолит остался отвечать за пользователей, посты, ленту и аутентификацию, а вся работа с личной перепиской (`POST /dialog/{user_id}/send`, `GET /dialog/{user_id}/list`) уехала сюда.

Сервис ориентирован на горизонтальное масштабирование хранилища: сообщения шардируются по паре собеседников (`conversation_id`) поверх **Citus**, что снимает проблему «hot shard» от очень активных пользователей.

> Парный монолит, в который этот сервис вставляется через Traefik, лежит в соседнем репозитории. Здесь — только subdomain «диалоги».

---

## Содержание

- [dialog-svc](#dialog-svc)
  - [Содержание](#содержание)
  - [Контракт API](#контракт-api)
    - [`GET /ws`](#get-ws)
    - [`POST /dialog/{user_id}/send`](#post-dialoguser_idsend)
    - [`GET /dialog/{user_id}/list`](#get-dialoguser_idlist)
    - [`GET /conversations`](#get-conversations)
    - [Коды ошибок](#коды-ошибок)
  - [WebSocket: архитектура и масштабирование](#websocket-архитектура-и-масштабирование)
    - [Принципы](#принципы)
    - [Локальный режим](#локальный-режим)
  - [Контракт с вышестоящим шлюзом (заголовки)](#контракт-с-вышестоящим-шлюзом-заголовки)
  - [Архитектура и работа с Citus](#архитектура-и-работа-с-citus)
    - [Индекс диалогов (`conversations`)](#индекс-диалогов-conversations)
  - [Конфигурация](#конфигурация)
  - [Запуск локально](#запуск-локально)
  - [Docker-образ (multi-arch)](#docker-образ-multi-arch)
  - [Метрики](#метрики)
  - [Логирование и трассировка](#логирование-и-трассировка)
  - [Структура репозитория](#структура-репозитория)
  - [Соответствие требованиям ДЗ](#соответствие-требованиям-дз)

---

## Контракт API

Сервис принимает HTTP+JSON и WebSocket. Все HTTP-эндпоинты без префикса версии — версионирование живёт **снаружи**, на уровне API-Gateway (Traefik): он принимает `/v2/dialog/...` и через middleware `stripprefix` отрезает `/v2`.

### `GET /ws`

Подключиться к общему WebSocket-каналу текущего пользователя. Требует заголовок `X-User-ID` (проставляется шлюзом). Через канал приходят входящие сообщения и другие live-события.

После установления соединения клиент получает события в формате:

```json
{
  "type": "message.new",
  "event_id": "...",
  "timestamp": "2025-06-21T08:30:00Z",
  "payload": {
    "message": {
      "id": "...",
      "from_user_id": 7,
      "to_user_id": 42,
      "text": "Привет!",
      "created_at": "2025-06-21T08:30:00Z"
    }
  }
}
```

Поддерживаемые типы событий:

| Тип | Описание | Гарантии |
|---|---|---|
| `message.new` | Новое входящее сообщение | Durable: если событие не дошло, сообщение можно забрать через `GET /dialog/{user_id}/list` |
| `message.ack` | Подтверждение создания сообщения | Durable |
| `typing` | Собеседник печатает | Ephemeral: может потеряться |
| `presence` | Изменение онлайн-статуса | Ephemeral |
| `error` | Ошибка от сервера | — |

### `POST /dialog/{user_id}/send`

Отправить сообщение пользователю `{user_id}` от лица аутентифицированного пользователя (см. заголовок `X-User-ID`).

Request:
```http
POST /dialog/42/send
Content-Type: application/json
X-User-ID: 7                # отправитель (проставляется шлюзом/монолитом)
X-Request-ID: trace-42      # сквозной идентификатор запроса

{ "text": "Привет!" }
```

Response `201 Created`:
```json
{
  "id": "…",
  "from_user_id": 7,
  "to_user_id":   42,
  "text": "Привет!",
  "created_at": "2025-06-21T08:30:00Z"
}
```

### `GET /dialog/{user_id}/list`

Получить переписку текущего пользователя с `{user_id}`. Сообщения возвращаются от старых к новым.

Request:
```http
GET /dialog/42/list
X-User-ID: 7
X-Request-ID: trace-42
```

Response `200 OK`:
```json
[
  {
    "id": "…",
    "from_user_id": 7,
    "to_user_id":   42,
    "text": "Привет!",
    "created_at": "2025-06-21T08:30:00Z"
  }
]
```

Если переписки нет — возвращается пустой массив `[]`, **не `null`**.

### `GET /conversations`

Получить список всех диалогов текущего пользователя с последним сообщением в каждом. Диалоги отсортированы от новых к старым.

Request:
```http
GET /conversations
X-User-ID: 7
X-Request-ID: trace-42
```

Response `200 OK`:
```json
[
  {
    "peer_id": 42,
    "last_message_text": "Привет!",
    "last_message_from": 7,
    "last_message_at": "2025-06-21T08:30:00Z"
  }
]
```

Если диалогов нет — возвращается пустой массив `[]`, **не `null`**.

### Коды ошибок

| Код | Когда |
|---|---|
| `400` | Невалидный JSON, невалидный `user_id` в пути |
| `401` | Отсутствует/невалидный `X-User-ID` |
| `404` | Неизвестный путь / action не `send` и не `list` |
| `405` | Неверный метод (например, GET на `/send` или не GET на `/ws`) |
| `500` | Ошибка БД |

---

## WebSocket: архитектура и масштабирование

```text
                                  ┌──────────────┐
                                  │    Client    │
                                  └──────┬───────┘
                                         │
                                 REST / WebSocket
                                         │
                                         ▼
                                  ┌─────────────┐
                                  │   Traefik   │
                                  └──────┬──────┘
                                         │
                           ┌─────────────────┴─────────────────┐
                           │                                   │
                           ▼                                   ▼
                    Dialog Service #1                    Dialog Service #2
                           │                                   │
                      ┌────┴────┐                         ┌────┴────┐
                      │         │                         │         │
                     WS       REST                       WS       REST
                      │         │                         │         │
                      └────┬────┘                         └────┬────┘
                           │                                   │
                           └──────────────┬────────────────────┘
                                          │
                                          ▼
                                       Redis
                              ┌─────────────────────┐
                              │ Pub/Sub + Presence  │
                              └─────────────────────┘
                                          │
                                          ▼
                                    PostgreSQL / Citus
                                    source of truth
```

### Принципы

- **Postgres/Citus — источник истины.** Все сообщения сохраняются в шардированной таблице `messages` перед любой live-доставкой.
- **Redis Pub/Sub — только live-слой.** Используется at-most-once доставка событий между репликами. Если Redis недоступен или клиент offline, сообщение не теряется — его можно получить через `GET /dialog/{user_id}/list`.
- **Presence.** Каждая реплика пишет в Redis `presence:{userID} = {instanceID}` с TTL 60 секунд и обновляет его каждые 20 секунд. При отправке сообщения сервис смотрит presence и либо доставляет локально, либо публикует в канал `ws:instance:{instanceID}` нужной реплики.
- **Backpressure.** У каждого клиента bounded send-канал (256 сообщений). Медленный клиент не может исчерпать память сервиса.
- **Heartbeat.** Ping/pong каждые 54 секунды освобождает ресурсы при молчаливом разрыве.

### Локальный режим

Если переменная `REDIS_ADDR` не задана, сервис использует in-memory `LocalBroadcaster`. Это удобно для локальной разработки, но не работает при горизонтальном масштабировании.

---

## Контракт с вышестоящим шлюзом (заголовки)

`dialog-svc` **не валидирует JWT** и не знает про секреты. Это сознательное решение: аутентификация осталась единственной ответственностью монолита, дублировать её в нескольких сервисах не хочется.

Сервис полагается на следующие заголовки, которые ставит **вышестоящий слой** (монолит-прокси при работе через legacy `/v1/...`, либо Traefik после `ForwardAuth` при работе через новый `/v2/...`):

| Заголовок | Обязательность | Назначение |
|---|---|---|
| `X-User-ID` | **обязателен** | Идентификатор аутентифицированного пользователя (int64). Без него — `401`. Поддерживается также `X-User-Id` (camel-case вариант) |
| `X-Request-ID` | желателен | Сквозной идентификатор запроса. Логируется в каждом запросе |
| `Content-Type: application/json` | для `POST /send` | — |

Снаружи (из публичного интернета) сервис недоступен — в `docker-compose.yml` монолита он живёт во внутренней Docker-сети `pgcluster`, опубликованных портов на хост нет. Это и есть его «защита»: добраться до него можно только через Traefik (с проверкой токена) или из монолита по внутреннему DNS.

---

## Архитектура и работа с Citus

```
                ┌────────────────────────┐
                │     dialog-svc :8080    │
                │  (этот репозиторий, Go) │
                └────────────┬───────────┘
                             │ pgx pool
                             ▼
                ┌────────────────────────┐
                │   citus-coordinator    │
                └────────────┬───────────┘
                             │ распределённые запросы
                ┌────────────┼────────────┐
                ▼            ▼            ▼
            worker-1     worker-2     worker-3
            (шарды)      (шарды)      (шарды)
```

- Таблица `messages` распределена по столбцу `conversation_id` (текст вида `idA:idB`, где `idA < idB`). Шард-ключ выбран **парой собеседников**, а не одним пользователем, — иначе «знаменитость» с миллионом сообщений уехала бы целиком на один шард («hot shard»). С парным ключом сообщения такого пользователя расходятся по всем шардам — по одному на каждого собеседника.
- Канонизация (всегда меньший идентификатор первым) гарантирует, что `Alice→Bob` и `Bob→Alice` попадают в один и тот же шард и тривиально читаются одним запросом.
- `SELECT … WHERE conversation_id = $1` уходит **в единственный шард** (single-shard query), без fan-out.
- Первичный ключ — `(conversation_id, id)`, потому что Citus требует, чтобы шард-колонка входила в PK.

### Индекс диалогов (`conversations`)

Для запроса «все мои диалоги» добавлена отдельная таблица-индекс `conversations`, шардированная по `owner_id` (владельцу списка). Это позволяет выполнять `GET /conversations` одним single-shard запросом вместо scatter-gather по всем шардам `messages`.

Ключевые моменты:
- **Fan-out on write:** при каждом отправленном сообщении обновляются **две строки** — одна для отправителя (`owner_id = from`, `peer_id = to`), другая для получателя (`owner_id = to`, `peer_id = from`). Запись дороже, чтение — мгновенное.
- **Best-effort:** обновление индекса происходит после сохранения сообщения. Если upsert упадёт, сообщение всё равно останется в `messages`, а ошибка будет залогирована.
- Первичный ключ — `(owner_id, peer_id)`, шард-колонка `owner_id` входит в PK, как требует Citus.

Схема (`db/init/init.sql`):

```sql
CREATE TABLE IF NOT EXISTS messages (
    id              uuid        NOT NULL DEFAULT gen_random_uuid(),
    conversation_id text        NOT NULL,   -- shard key
    from_user_id    bigint      NOT NULL,
    to_user_id      bigint      NOT NULL,
    text            text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (conversation_id, id)
);

CREATE TABLE IF NOT EXISTS conversations (
    owner_id          bigint      NOT NULL,   -- shard key
    peer_id           bigint      NOT NULL,
    conversation_id   text        NOT NULL,
    last_message_id   uuid,
    last_message_text text,
    last_message_from bigint,
    last_message_at   timestamptz,
    updated_at        timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (owner_id, peer_id)
);
```

Регистрация workers и команды `create_distributed_table` выполняются на стороне Citus-кластера (в `docker-compose.yml` монолита это делает однократный джоб `citus-setup`):

```sql
SELECT create_distributed_table('messages', 'conversation_id', shard_count => 32);
SELECT create_distributed_table('conversations', 'owner_id', shard_count => 32);
```

---

## Конфигурация

Всё через переменные окружения (см. `internal/config/config.go`).

| Переменная | Значение по умолчанию | Назначение |
|---|---|---|
| `SERVER_ADDR` | `:8080` | Адрес HTTP-сервера |
| `LOG_LEVEL` | `info` | `debug` включает `slog.LevelDebug` |
| `CITUS_HOST` | `localhost` | Хост Citus-координатора |
| `CITUS_PORT` | `5435` | Порт координатора |
| `CITUS_DB` | `social_dialogs` | Имя БД |
| `CITUS_USER` | `citus_user` | Пользователь |
| `CITUS_PASSWORD` | `citus_pass` | Пароль |
| `REDIS_ADDR` | — | Адрес Redis (`host:port`). Если пусто — локальный режим |
| `REDIS_PASSWORD` | — | Пароль Redis |
| `INSTANCE_ID` | — | Идентификатор реплики для Pub/Sub. Если пусто — генерируется UUID |

DSN собирается в `Config.CitusDSN()` как `postgres://user:pass@host:port/db?sslmode=disable`.

---

## Запуск локально

В `docker-compose.yml` этого репозитория поднимается **самодостаточная** среда для разработки: Postgres, Redis, две реплики dialog-svc, Prometheus и Grafana. Две реплики нужны, чтобы вживую проверить cross-instance WebSocket delivery через Redis Pub/Sub.

```bash
docker compose up -d --build
```

После старта:

```bash
# REST: отправить сообщение
curl -s -X POST http://localhost:8080/dialog/42/send \
  -H 'Content-Type: application/json' \
  -H "X-User-ID: 7" \
  -H 'X-Request-ID: local-test-1' \
  -d '{"text":"hello"}'

# REST: список диалогов текущего пользователя
curl -s -X GET http://localhost:8080/conversations \
  -H "X-User-ID: 7" \
  -H 'X-Request-ID: local-test-2'

# WebSocket: подключиться как получатель (требуется websocat)
websocat ws://localhost:8081/ws -H "X-User-ID: 42"
```

Интеграционный тест cross-instance доставки:

```bash
python3 test/ws_test.py
# или с нестандартными портами
BASE_URL_1=ws://localhost:8084 BASE_URL_2=ws://localhost:8085 HTTP_URL_1=http://localhost:8084 python3 test/ws_test.py
```

Дашборды/метрики:

| URL | Что |
|---|---|
| `http://localhost:8080` | dialog-svc реплика #1 |
| `http://localhost:8081` | dialog-svc реплика #2 |
| `http://localhost:9090` | Prometheus |
| `http://localhost:3000` | Grafana |

> В «боевом» сетапе монолита этот compose **не используется** — там сервис подключается к настоящему Citus-кластеру через переменные окружения.

---

## Docker-образ (multi-arch)

Образ публикуется в Docker Hub:

- **`mblkuta/dialog-svc:0.2.1`**
- Собран как **manifest list** под `linux/amd64` и `linux/arm64`, поэтому корректно подтянется и на CI/серверах x86, и локально на Apple Silicon (M1/M2/M3) без эмуляции.

Команда сборки и публикации:

```bash
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t mblkuta/dialog-svc:0.2.1 \
  -t mblkuta/dialog-svc:latest \
  --push .
```

В `docker-compose.yml` монолита сервис подключается одной строкой:

```yaml
dialog_svc:
  image: mblkuta/dialog-svc:0.2.1
  environment:
    CITUS_HOST: citus-coordinator
    CITUS_PORT: 5432
    CITUS_DB:   social_dialogs
    CITUS_USER: citus_user
    CITUS_PASSWORD: citus_pass
    SERVER_ADDR: :8080
```

---

## Метрики

Добавлены метрики для WebSocket и Redis:

| Метрика | Тип | Описание |
|---|---|---|
| `websocket_connections_active` | gauge | Активные WebSocket-соединения |
| `websocket_connections_total` | counter | Всего установленных соединений |
| `websocket_messages_received_total` | counter | Сообщений от клиентов |
| `websocket_messages_sent_total` | counter | Сообщений клиентам |
| `websocket_send_errors_total` | counter | Ошибок отправки |
| `websocket_events_dropped_total` | counter | Событий, дропнутых из-за перегрузки Hub |
| `redis_publish_total` | counter | Публикаций в Redis Pub/Sub |
| `redis_publish_errors_total` | counter | Ошибок публикаций |
| `redis_subscriber_messages_total` | counter | Сообщений, полученных из Redis |
| `message_delivery_latency_seconds` | histogram | Задержка доставки сообщения (persist → WS push) |

---

## Логирование и трассировка

- Логи структурированные, формат **JSON** (`log/slog` + `slog.NewJSONHandler`). Уровень переключается переменной `LOG_LEVEL`.
- В каждой записи на входе хендлеров присутствует поле `REQUEST-ID` — это значение заголовка `X-Request-ID`, переданного шлюзом. Этого достаточно, чтобы склеить трассу запроса между Traefik → монолит → dialog-svc обычным `grep` по `X-Request-ID`.
- Базовая инструментация HTTP покрыта middleware из `internal/metrics` (счётчики/гистограммы запросов для Prometheus).

Пример склейки логов (на стороне монолита):

```bash
docker compose logs app dialog_svc | grep trace-42
```

---

## Структура репозитория

```
.
├── Dockerfile                  # multi-stage сборка, итоговый образ ~ alpine
├── docker-compose.yml          # локальная среда разработки (Postgres + Redis + 2 реплики)
├── main.go                     # entrypoint, init pgxpool к Citus, запуск HTTP/WS
├── prometheus.yml              # scrape-конфиг для локального Prometheus
├── db/
│   └── init/init.sql           # схема messages (используется в локальном compose)
├── test/
│   └── ws_test.py              # интеграционный тест WebSocket-доставки
└── internal/
    ├── config/                 # Config + CitusDSN() + Redis-конфиг
    ├── handlers/
    │   ├── server.go           # роутинг /dialog/, /ws, /metrics
    │   ├── dialog.go           # send / list, разбор X-User-ID и X-Request-ID
    │   └── response.go         # writeJSON helper
    ├── services/
    │   └── dialog_service.go   # бизнес-логика + WebSocket push после persist
    ├── store/
    │   ├── db.go               # интерфейс DB (pgxpool-совместимый)
    │   ├── dialog_store.go     # insert/select + канонический conversation_id
    │   └── errors.go
    ├── models/
    │   └── dialog.go           # Message, SendMessageDTO, GetMessageDTO
    ├── metrics/                # Prometheus middleware + WS/Redis метрики
    └── websocket/              # WebSocket layer
        ├── event.go            # Event envelope + payload types
        ├── broadcaster.go      # интерфейс Broadcaster
        ├── hub.go              # in-memory Hub + клиенты
        ├── client.go           # read/write pumps, heartbeat, backpressure
        ├── handler.go          # HTTP upgrade → WebSocket
        ├── local_broadcaster.go # in-memory реализация Broadcaster
        └── redis_broadcaster.go # Redis Pub/Sub + presence реализация
```

---

## Соответствие требованиям ДЗ

| Требование | Реализация |
|---|---|
| Подсистема диалогов вынесена в отдельный сервис | Этот репозиторий — самостоятельный Go-сервис, образ публикуется отдельно |
| Описан протокол взаимодействия | REST/HTTP+JSON + WebSocket, заголовки `X-User-ID`, `X-Request-ID` — см. разделы выше |
| Поддержка старых клиентов | Реализована на стороне монолита: legacy-роуты `/v1/dialog/...` принимаются монолитом и проксируются сюда |
| Новые клиенты ходят через новый API | `/v2/dialog/...` идёт через Traefik напрямую в этот сервис, JWT валидируется через ForwardAuth в монолите |
| WebSocket для live-сообщений | `GET /ws` с envelope-протоколом; доставка через in-memory Hub или Redis Pub/Sub |
| Горизонтальное масштабирование WebSocket | Redis Pub/Sub + presence: каждая реплика подписана на свой канал `ws:instance:{id}` |
| Отказоустойчивость | Redis — только live-слой; сообщения хранятся в Postgres/Citus, при reconnect забираются через `/list` |
| Backpressure | Bounded send-канал клиента (256 сообщений); Hub inbound channel (1024) |
| Метрики | Prometheus: WS connections, WS messages, Redis pub/sub, message delivery latency |
| Сквозное логирование | `X-Request-ID` логируется на входе каждого хендлера, формат JSON через `log/slog` |
| Готовый к запуску артефакт | Multi-arch Docker-образ + локальный `docker-compose.yml` с двумя репликами |
