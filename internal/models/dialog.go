package models

import (
	"time"

	"github.com/google/uuid"
)

// Message is a single chat message stored in Citus.
type Message struct {
	ID             uuid.UUID `json:"id"`
	ConversationID string    `json:"conversation_id"` // shard key: sorted pair of user IDs
	FromUserID     int64     `json:"from_user_id"`
	ToUserID       int64     `json:"to_user_id"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
}

// SendMessageDTO is the request body for POST /dialog/{user_id}/send.
type SendMessageDTO struct {
	Text string `json:"text"`
}

// GetMessageDTO is what we return to the client.
type GetMessageDTO struct {
	ID         uuid.UUID `json:"id"`
	FromUserID int64     `json:"from_user_id"`
	ToUserID   int64     `json:"to_user_id"`
	Text       string    `json:"text"`
	CreatedAt  time.Time `json:"created_at"`
}

// Conversation is the per-user index row for a dialog.
// It is sharded by owner_id so that "all my conversations" is a single-shard query.
type Conversation struct {
	OwnerID         int64     `json:"owner_id"`
	PeerID          int64     `json:"peer_id"`
	ConversationID  string    `json:"conversation_id"`
	LastMessageID   uuid.UUID `json:"last_message_id"`
	LastMessageText string    `json:"last_message_text"`
	LastMessageFrom int64     `json:"last_message_from"`
	LastMessageAt   time.Time `json:"last_message_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ConversationDTO is the response for GET /conversations.
type ConversationDTO struct {
	PeerID          int64     `json:"peer_id"`
	LastMessageText string    `json:"last_message_text"`
	LastMessageFrom int64     `json:"last_message_from"`
	LastMessageAt   time.Time `json:"last_message_at"`
}
