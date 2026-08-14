package websocket

import (
	"log/slog"
	"sync"

	"example.com/highload/dialog-svc/internal/metrics"
	"github.com/google/uuid"
)

// Hub хранит активные WebSocket-соединения, сгруппированные по userID.
// Один пользователь может иметь несколько одновременных соединений
// (телефон, ноутбук, браузер).
type Hub struct {
	mu      sync.RWMutex
	clients map[uuid.UUID]map[*Client]struct{}

	// register/unregister — каналы для безопасного изменения состояния
	// из goroutine клиентов.
	register   chan *Client
	unregister chan *Client

	// inbound получает события, которые нужно доставить пользователям
	// на текущей реплике.
	inbound chan inboundEvent

	// stop сигнализирует об остановке Hub.
	stop chan struct{}
}

type inboundEvent struct {
	userID uuid.UUID
	event  Event
}

// NewHub создаёт новый Hub.
func NewHub() *Hub {
	return &Hub{
		clients:    make(map[uuid.UUID]map[*Client]struct{}),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		inbound:    make(chan inboundEvent, 1024),
		stop:       make(chan struct{}),
	}
}

// Run запускает цикл обработки регистрации/дерегистрации клиентов
// и доставки событий. Должен выполняться в отдельной goroutine.
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.add(client)
		case client := <-h.unregister:
			h.remove(client)
		case msg := <-h.inbound:
			h.deliver(msg.userID, msg.event)
		case <-h.stop:
			return
		}
	}
}

// Stop останавливает цикл Hub.
func (h *Hub) Stop() {
	close(h.stop)
}

// Register добавляет клиента в Hub.
func (h *Hub) Register(c *Client) {
	h.register <- c
}

// Unregister удаляет клиента из Hub.
func (h *Hub) Unregister(c *Client) {
	h.unregister <- c
}

// Push отправляет событие всем соединениям пользователя на текущей реплике.
func (h *Hub) Push(userID uuid.UUID, event Event) error {
	select {
	case h.inbound <- inboundEvent{userID: userID, event: event}:
		return nil
	default:
		// Если inbound переполнен, дропаем событие. Это может случиться
		// только при катастрофической перегрузке Hub; durable-события
		// не теряются, т.к. хранятся в Postgres.
		slog.Warn("websocket hub inbound channel full, dropping event",
			"user_id", userID, "event_type", event.Type)
		metrics.WebSocketEventsDroppedTotal.Inc()
		return nil
	}
}

// Broadcast рассылает событие всем подключённым клиентам текущей реплики.
func (h *Hub) Broadcast(event Event) error {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, clients := range h.clients {
		for c := range clients {
			c.Send(event)
		}
	}
	return nil
}

func (h *Hub) add(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*Client]struct{})
	}
	h.clients[c.userID][c] = struct{}{}

	metrics.WebSocketConnectionsActive.Inc()
	metrics.WebSocketConnectionsTotal.Inc()

	slog.Info("websocket client registered",
		"user_id", c.userID,
		"active", len(h.clients[c.userID]),
	)
}

func (h *Hub) remove(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if clients, ok := h.clients[c.userID]; ok {
		delete(clients, c)
		if len(clients) == 0 {
			delete(h.clients, c.userID)
		}
	}

	metrics.WebSocketConnectionsActive.Dec()

	slog.Info("websocket client unregistered",
		"user_id", c.userID,
		"remaining", len(h.clients[c.userID]),
	)
}

func (h *Hub) deliver(userID uuid.UUID, event Event) {
	h.mu.RLock()
	clients := h.clients[userID]
	h.mu.RUnlock()

	if len(clients) == 0 {
		return
	}

	for c := range clients {
		c.Send(event)
	}

	metrics.WebSocketMessagesSentTotal.Add(float64(len(clients)))
}

// hasConnections возвращает true, если у пользователя есть активные
// соединения на текущей реплике.
func (h *Hub) hasConnections(userID uuid.UUID) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	clients, ok := h.clients[userID]
	return ok && len(clients) > 0
}
