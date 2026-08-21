# Dialog Service (Сервис диалогов)

Микросервис чатов между покупателями и продавцами для интернет-сервиса по размещению объявлений (финальный проект). Поддерживает диалоги, сообщения и realtime-обмен через WebSocket. Написан на Go.

- **GitHub:** https://github.com/n-mark/dialog-svc
- **DockerHub:** [`mblkuta/dialog-svc`](https://hub.docker.com/r/mblkuta/dialog-svc)

## Возможности

- Диалоги и сообщения (`/api/v1/dialog`, `/api/v1/conversations`)
- WebSocket-подключения (`/api/v1/ws`)
- Broadcast сообщений между инстансами через Redis Pub/Sub
- Хранение в PostgreSQL/Citus (шардируемая схема)

## Технологии

- Go, PostgreSQL (Citus-совместимая схема), Redis
- WebSocket
- Docker / docker-compose

## Структура проекта

```text
main.go        # точка входа
internal/      # бизнес-логика, обработчики, хранилище, broadcast
db/init/       # SQL-инициализация БД
test/          # тесты
```

## Переменные окружения

| Переменная | Описание | Пример |
|---|---|---|
| `APP_PORT` / `SERVER_ADDR` | Порт HTTP-сервера | `8080` |
| `CITUS_HOST` / `CITUS_PORT` | Хост/порт PostgreSQL/Citus | `postgres-dialog` / `5432` |
| `CITUS_DB` | Имя БД | `dialogdb` |
| `CITUS_USER` / `CITUS_PASSWORD` | Учётные данные БД | `dialog_user` |
| `REDIS_ADDR` | Адрес Redis | `redis:6379` |
| `BROADCAST_TYPE` | Тип broadcast | `redis` |

## Запуск

### Docker Compose

```bash
docker compose up -d
```

### Локально

```bash
go run ./main.go
```

## Эндпоинты

- `GET /health` — health-check
- `/api/v1/dialog/...` — диалоги
- `/api/v1/conversations/...` — переписки
- `/api/v1/ws` — WebSocket

## Связанные репозитории

Инфраструктура всего проекта (k8s, Helm, docker-compose всего стека): https://github.com/n-mark/final-project