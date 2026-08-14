package websocket

import "github.com/google/uuid"

// Broadcaster абстрагирует доставку WebSocket-событий пользователям.
//
// In-memory реализация (LocalBroadcaster) используется для одной реплики.
// Redis-реализация (RedisBroadcaster) обеспечивает доставку между репликами
// сервиса через Pub/Sub + presence.
//
// Интерфейс позволяет менять транспорт без изменения бизнес-логики.
type Broadcaster interface {
	// Push отправляет событие всем соединениям указанного пользователя.
	// Если пользователь не подключён к текущей реплике, реализация сама
	// решает, как доставить событие (например, через Redis Pub/Sub).
	Push(userID uuid.UUID, event Event) error

	// Broadcast отправляет событие всем подключённым пользователям
	// (используется для глобальных анонсов, не для личных сообщений).
	Broadcast(event Event) error

	// Close завершает работу бродкастера.
	Close() error
}
