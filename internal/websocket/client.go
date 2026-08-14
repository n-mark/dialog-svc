package websocket

import (
	"log/slog"
	"net/http"
	"time"

	"example.com/highload/dialog-svc/internal/metrics"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	// writeWait — таймаут на запись в WebSocket.
	writeWait = 10 * time.Second

	// pongWait — как долго ждём pong от клиента.
	pongWait = 60 * time.Second

	// pingPeriod — период отправки ping. Должен быть меньше pongWait.
	pingPeriod = (pongWait * 9) / 10

	// sendBufferSize — максимальное количество исходящих сообщений,
	// которые буферизуются для одного клиента. При переполнении
	// медленный клиент отключается (backpressure).
	sendBufferSize = 256

	// maxMessageSize — максимальный размер входящего сообщения.
	maxMessageSize = 64 * 1024
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// Проверка Origin отключена, т.к. сервис стоит за шлюзом (Traefik/монолит),
	// который отвечает за CORS и аутентификацию.
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Client представляет одно WebSocket-соединение аутентифицированного пользователя.
type Client struct {
	hub               *Hub
	userID            uuid.UUID
	conn              *websocket.Conn
	send              chan Event
	presenceRegistrar PresenceRegistrar
}

// NewClient создаёт клиента. Не запускает goroutine — это делает Handler.
func NewClient(hub *Hub, userID uuid.UUID, conn *websocket.Conn) *Client {
	return &Client{
		hub:    hub,
		userID: userID,
		conn:   conn,
		send:   make(chan Event, sendBufferSize),
	}
}

// Send ставит событие в очередь на отправку клиенту.
// Если очередь переполнена, возвращает false — вызыватель может решить,
// дропнуть ли ephemeral-событие или отключить клиента.
func (c *Client) Send(event Event) bool {
	select {
	case c.send <- event:
		return true
	default:
		return false
	}
}

// readPump читает сообщения от клиента и обрабатывает ping/pong.
// Завершается при ошибке чтения или закрытии соединения.
func (c *Client) readPump() {
	defer func() {
		c.hub.Unregister(c)
		if c.presenceRegistrar != nil {
			_ = c.presenceRegistrar.UnregisterPresence(c.userID)
		}
		_ = c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, _, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				slog.Warn("websocket unexpected close", "user_id", c.userID, "error", err)
			}
			break
		}

		// Входящие клиентские сообщения пока не обрабатываем.
		// В будущем здесь может быть обработка typing/presence/read receipts.
		metrics.WebSocketMessagesReceivedTotal.Inc()
	}
}

// writePump отправляет сообщения из очереди клиенту и шлёт ping.
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case event, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Канал закрыт — закрываем соединение.
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			if err := c.conn.WriteJSON(event); err != nil {
				slog.Warn("websocket write error", "user_id", c.userID, "error", err)
				metrics.WebSocketSendErrorsTotal.Inc()
				return
			}

		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
