package websocket

import "github.com/google/uuid"

// LocalBroadcaster — in-memory реализация Broadcaster.
// Используется, когда сервис работает в одном инстансе или Redis недоступен.
// Все события доставляются только локальным клиентам текущего Hub.
type LocalBroadcaster struct {
	hub *Hub
}

// NewLocalBroadcaster создаёт локальный бродкастер.
func NewLocalBroadcaster(hub *Hub) *LocalBroadcaster {
	return &LocalBroadcaster{hub: hub}
}

// Push отправляет событие локальным соединениям пользователя.
func (b *LocalBroadcaster) Push(userID uuid.UUID, event Event) error {
	return b.hub.Push(userID, event)
}

// Broadcast рассылает событие всем локальным клиентам.
func (b *LocalBroadcaster) Broadcast(event Event) error {
	return b.hub.Broadcast(event)
}

// Close не требует освобождения ресурсов.
func (b *LocalBroadcaster) Close() error {
	return nil
}

// compile-time check
var _ Broadcaster = (*LocalBroadcaster)(nil)
