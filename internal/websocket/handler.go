package websocket

import (
	"log/slog"
	"net/http"

	"github.com/google/uuid"
)

// PresenceRegistrar позволяет Handler-у регистрировать/дерегистрировать
// presence пользователя в Redis (или другом хранилище).
type PresenceRegistrar interface {
	RegisterPresence(userID uuid.UUID) error
	UnregisterPresence(userID uuid.UUID) error
}

// Handler обрабатывает HTTP-апгрейд в WebSocket.
type Handler struct {
	hub               *Hub
	presenceRegistrar PresenceRegistrar
}

// NewHandler создаёт WebSocket-обработчик.
// presenceRegistrar может быть nil, если presence не используется (in-memory режим).
func NewHandler(hub *Hub, presenceRegistrar PresenceRegistrar) *Handler {
	return &Handler{hub: hub, presenceRegistrar: presenceRegistrar}
}

// ServeHTTP обрабатывает GET /ws.
// Требует заголовок X-User-ID (или X-User-Id), проставляемый вышестоящим шлюзом.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	requestID := r.Header.Get("X-Request-ID")
	userIDStr := r.Header.Get("X-User-ID")
	if userIDStr == "" {
		userIDStr = r.Header.Get("X-User-Id")
	}
	if userIDStr == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		http.Error(w, "invalid authenticated user id", http.StatusUnauthorized)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Warn("websocket upgrade failed", "error", err, "request_id", requestID)
		return
	}

	// Регистрируем presence до добавления в Hub, чтобы другие реплики
	// знали, куда доставлять сообщения.
	if h.presenceRegistrar != nil {
		if err := h.presenceRegistrar.RegisterPresence(userID); err != nil {
			slog.Warn("failed to register presence", "user_id", userID, "error", err)
			_ = conn.Close()
			return
		}
	}

	client := NewClient(h.hub, userID, conn)
	client.presenceRegistrar = h.presenceRegistrar
	h.hub.Register(client)

	// readPump и writePump работают в отдельных goroutine.
	// readPump отвечает за чтение и дерегистрацию при разрыве.
	// writePump отвечает за запись и heartbeat.
	go client.writePump()
	go client.readPump()

	slog.Info("websocket connection established",
		"user_id", userID,
		"request_id", requestID,
	)
}
