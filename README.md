# dialog-svc

Сервис **диалогов** для учебного проекта OTUS Highload. Был выделен из монолита (`https://github.com/n-mark/highload/tree/homework8`) в рамках ДЗ «Разделение монолита на сервисы»: монолит остался отвечать за пользователей, посты, ленту и аутентификацию, а вся работа с личной перепиской (`POST /dialog/{user_id}/send`, `GET /dialog/{user_id}/list`) уехала сюда.

Сервис ориентирован на горизонтальное масштабирование хранилища: сообщения шардируются по паре собеседников (`conversation_id`) поверх **Citus**, что снимает проблему «hot shard» от очень активных пользователей.

> Парный монолит, в который этот сервис вставляется через Traefik, лежит в соседнем репозитории. Здесь — только subdomain «диалоги».

---

## Содержание

- [Контракт API](#контракт-api)
- [Контракт с вышестоящим шлюзом (заголовки)](#контракт-с-вышестоящим-шлюзом-заголовки)
- [Архитектура и работа с Citus](#архитектура-и-работа-с-citus)
- [Конфигурация](#конфигурация)
- [Запуск локально](#запуск-локально)
- [Docker-образ (multi-arch)](#docker-образ-multi-arch)
- [Логирование и трассировка](#логирование-и-трассировка)
- [Структура репозитория](#структура-репозитория)

---

## Контракт API

Сервис принимает HTTP+JSON. Все эндпоинты без префикса версии — версионирование живёт **снаружи**, на уровне API-Gateway (Traefik): он принимает `/v2/dialog/...` и через middleware `stripprefix` отрезает `/v2`.

### `POST /dialog/{user_id}/send`

Отправить сообщение пользователю `{user_id}` от лица аутентифицированного пользователя (см. заголовок `X-User-ID`).

Request:
```http
POST /dialog/b5b1a2e4-.../send
Content-Type: application/json
X-User-ID: 6a1c…           # отправитель (проставляется шлюзом/монолитом)
X-Request-ID: trace-42     # сквозной идентификатор запроса

{ "text": "Привет!" }
```

Response `201 Created`:
```json
{
  "id": "…",
  "from_user_id": "6a1c…",
  "to_user_id":   "b5b1…",
  "text": "Привет!",
  "created_at": "2025-06-21T08:30:00Z"
}
```

### `GET /dialog/{user_id}/list`

Получить переписку текущего пользователя с `{user_id}`. Сообщения возвращаются от старых к новым.

Request:
```http
GET /dialog/b5b1a2e4-.../list
X-User-ID: 6a1c…
X-Request-ID: trace-42
```

Response `200 OK`:
```json
[
  {
    "id": "…",
    "from_user_id": "6a1c…",
    "to_user_id":   "b5b1…",
    "text": "Привет!",
    "created_at": "2025-06-21T08:30:00Z"
  }
]
```

Если переписки нет — возвращается пустой массив `[]`, **не `null`**.

### Коды ошибок

| Код | Когда |
|---|---|
| `400` | Невалидный JSON, невалидный `user_id` в пути |
| `401` | Отсутствует/невалидный `X-User-ID` |
| `404` | Неизвестный путь / action не `send` и не `list` |
| `405` | Неверный метод (например, GET на `/send`) |
| `500` | Ошибка БД |

---

## Контракт с вышестоящим шлюзом (заголовки)

`dialog-svc` **не валидирует JWT** и не знает про секреты. Это сознательное решение: аутентификация осталась единственной ответственностью монолита, дублировать её в нескольких сервисах не хочется.

Сервис полагается на следующие заголовки, которые ставит **вышестоящий слой** (монолит-прокси при работе через legacy `/v1/...`, либо Traefik после `ForwardAuth` при работе через новый `/v2/...`):

| Заголовок | Обязательность | Назначение |
|---|---|---|
| `X-User-ID` | **обязателен** | UUID аутентифицированного пользователя. Без него — `401`. Поддерживается также `X-User-Id` (camel-case вариант) |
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

- Таблица `messages` распределена по столбцу `conversation_id` (текст вида `uuidA:uuidB`, где `uuidA < uuidB`). Шард-ключ выбран **парой собеседников**, а не одним пользователем, — иначе «знаменитость» с миллионом сообщений уехала бы целиком на один шард («hot shard»). С парным ключом сообщения такого пользователя расходятся по всем шардам — по одному на каждого собеседника.
- Канонизация (всегда меньший UUID первым) гарантирует, что `Alice→Bob` и `Bob→Alice` попадают в один и тот же шард и тривиально читаются одним запросом.
- `SELECT … WHERE conversation_id = $1` уходит **в единственный шард** (single-shard query), без fan-out.
- Первичный ключ — `(conversation_id, id)`, потому что Citus требует, чтобы шард-колонка входила в PK.

Схема (`db/init/init.sql`):

```sql
CREATE TABLE IF NOT EXISTS messages (
    id              uuid        NOT NULL DEFAULT gen_random_uuid(),
    conversation_id text        NOT NULL,   -- shard key
    from_user_id    uuid        NOT NULL,
    to_user_id      uuid        NOT NULL,
    text            text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (conversation_id, id)
);
```

Регистрация workers и команда `create_distributed_table('messages', 'conversation_id', shard_count => 32)` выполняются на стороне Citus-кластера (в `docker-compose.yml` монолита это делает однократный джоб `citus-setup`).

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

DSN собирается в `Config.CitusDSN()` как `postgres://user:pass@host:port/db?sslmode=disable`.

---

## Запуск локально

В `docker-compose.yml` этого репозитория поднимается **самодостаточная** среда для разработки: один обычный Postgres (без Citus — для скорости старта) с уже накатанной схемой, сам сервис, Prometheus и Grafana.

```bash
docker compose up -d --build
```

После старта:

```bash
curl -s -X POST http://localhost:8080/dialog/$(uuidgen)/send \
  -H 'Content-Type: application/json' \
  -H "X-User-ID: $(uuidgen)" \
  -H 'X-Request-ID: local-test-1' \
  -d '{"text":"hello"}'
```

Дашборды/метрики:

| URL | Что |
|---|---|
| `http://localhost:8080` | сам сервис |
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
├── docker-compose.yml          # локальная среда разработки (Postgres + сервис)
├── main.go                     # entrypoint, init pgxpool к Citus, запуск HTTP
├── prometheus.yml              # scrape-конфиг для локального Prometheus
├── db/
│   └── init/init.sql           # схема messages (используется в локальном compose)
└── internal/
    ├── config/                 # Config + CitusDSN()
    ├── handlers/
    │   ├── server.go           # роутинг /dialog/
    │   ├── dialog.go           # send / list, разбор X-User-ID и X-Request-ID
    │   └── response.go         # writeJSON helper
    ├── services/
    │   └── dialog_service.go   # бизнес-логика (валидация, сборка ответа)
    ├── store/
    │   ├── db.go               # интерфейс DB (pgxpool-совместимый)
    │   ├── dialog_store.go     # insert/select + канонический conversation_id
    │   └── errors.go
    ├── models/
    │   └── dialog.go           # Message, SendMessageDTO, GetMessageDTO
    └── metrics/                # Prometheus middleware
```

---

## Соответствие требованиям ДЗ

| Требование | Реализация |
|---|---|
| Подсистема диалогов вынесена в отдельный сервис | Этот репозиторий — самостоятельный Go-сервис, образ публикуется отдельно |
| Описан протокол взаимодействия | REST/HTTP+JSON, заголовки `X-User-ID`, `X-Request-ID` — см. разделы выше |
| Поддержка старых клиентов | Реализована на стороне монолита: legacy-роуты `/v1/dialog/...` принимаются монолитом и проксируются сюда |
| Новые клиенты ходят через новый API | `/v2/dialog/...` идёт через Traefik напрямую в этот сервис, JWT валидируется через ForwardAuth в монолите |
| Сквозное логирование | `X-Request-ID` логируется на входе каждого хендлера, формат JSON через `log/slog` |
| Готовый к запуску артефакт | Multi-arch Docker-образ `mblkuta/dialog-svc:0.2.1` + локальный `docker-compose.yml` |
