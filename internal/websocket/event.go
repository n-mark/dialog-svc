package websocket

import (
	"encoding/json"
	"time"

	"example.com/highload/dialog-svc/internal/models"
	"github.com/google/uuid"
)

// EventType — тип WebSocket-события.
type EventType string

const (
	// EventMessageNew — новое входящее сообщение (durable, не теряется).
	EventMessageNew EventType = "message.new"
	// EventMessageAck — подтверждение доставки/создания сообщения.
	EventMessageAck EventType = "message.ack"
	// EventTyping — индикатор набора текста (ephemeral, может теряться).
	EventTyping EventType = "typing"
	// EventPresence — изменение статуса пользователя (ephemeral).
	EventPresence EventType = "presence"
	// EventError — ошибка, которую сервер отправляет клиенту.
	EventError EventType = "error"
)

// Event — универсальный envelope для WebSocket-сообщений.
type Event struct {
	Type      EventType       `json:"type"`
	EventID   uuid.UUID       `json:"event_id"`
	Timestamp time.Time       `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

// MessageNewPayload — payload для EventMessageNew.
type MessageNewPayload struct {
	Message models.GetMessageDTO `json:"message"`
}

// MessageAckPayload — payload для EventMessageAck.
type MessageAckPayload struct {
	ClientMessageID uuid.UUID            `json:"client_message_id,omitempty"`
	Message         models.GetMessageDTO `json:"message"`
}

// TypingPayload — payload для EventTyping.
type TypingPayload struct {
	DialogID uuid.UUID `json:"dialog_id"`
	UserID   uuid.UUID `json:"user_id"`
	Typing   bool      `json:"typing"`
}

// PresencePayload — payload для EventPresence.
type PresencePayload struct {
	UserID   uuid.UUID `json:"user_id"`
	Status   string    `json:"status"` // "online" | "offline"
	Instance string    `json:"instance,omitempty"`
}

// ErrorPayload — payload для EventError.
type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// NewEvent создаёт событие с заполненными мета-полями.
func NewEvent(eventType EventType, payload any) (Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, err
	}
	return Event{
		Type:      eventType,
		EventID:   uuid.New(),
		Timestamp: time.Now().UTC(),
		Payload:   raw,
	}, nil
}

// MustNewEvent аналогичен NewEvent, но паникует при ошибке сериализации.
// Удобен для внутреннего использования, где payload заведомо сериализуем.
func MustNewEvent(eventType EventType, payload any) Event {
	ev, err := NewEvent(eventType, payload)
	if err != nil {
		panic(err)
	}
	return ev
}

// Bytes возвращает JSON-представление события.
func (e Event) Bytes() []byte {
	b, _ := json.Marshal(e)
	return b
}
