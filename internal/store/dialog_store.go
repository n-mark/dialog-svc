package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"example.com/highload/dialog-svc/internal/models"
	"github.com/jackc/pgx/v5"
)

var ErrMessageNotFound = errors.New("message not found")

// DialogStore persists messages in Citus (sharded by conversation_id).
// It uses a separate DB connection pool so that the existing master/replica
// logic for the main PostgreSQL cluster is completely untouched.
type DialogStore struct {
	db DB // points to the Citus coordinator
}

func NewDialogStore(db DB) *DialogStore {
	return &DialogStore{db: db}
}

// conversationID returns a stable, canonical shard key for a pair of users.
// We always put the smaller user ID first so that the key is
// identical regardless of who initiated the query or the message.
//
// "Lady Gaga effect" mitigation: because the key encodes the *pair*, a single
// prolific user's messages are distributed across every shard (one per
// conversation partner) instead of being funnelled into a single hot shard.
func conversationID(a, b int64) string {
	if a < b {
		return fmt.Sprintf("%d:%d", a, b)
	}
	return fmt.Sprintf("%d:%d", b, a)
}

// Send inserts a new message into the Citus cluster.
func (s *DialogStore) Send(ctx context.Context, fromUserID, toUserID int64, text string) (models.Message, error) {
	convID := conversationID(fromUserID, toUserID)

	var msg models.Message
	err := s.db.QueryRow(ctx,
		`INSERT INTO messages (conversation_id, from_user_id, to_user_id, text)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, conversation_id, from_user_id, to_user_id, text, created_at`,
		convID, fromUserID, toUserID, text,
	).Scan(&msg.ID, &msg.ConversationID, &msg.FromUserID, &msg.ToUserID, &msg.Text, &msg.CreatedAt)
	if err != nil {
		return models.Message{}, fmt.Errorf("dialog store send: %w", err)
	}
	return msg, nil
}

// List returns all messages for the conversation between userA and userB,
// ordered from oldest to newest.
// Because both sides share the same conversation_id, Citus routes this query
// to exactly one shard — no cross-shard fan-out needed.
func (s *DialogStore) List(ctx context.Context, userA, userB int64) ([]models.Message, error) {
	convID := conversationID(userA, userB)

	rows, err := s.db.Query(ctx,
		`SELECT id, conversation_id, from_user_id, to_user_id, text, created_at
		 FROM messages
		 WHERE conversation_id = $1
		 ORDER BY created_at ASC`,
		convID,
	)
	if err != nil {
		return nil, fmt.Errorf("dialog store list: %w", err)
	}
	defer rows.Close()

	var msgs []models.Message
	for rows.Next() {
		var m models.Message
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.FromUserID, &m.ToUserID, &m.Text, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("dialog store scan: %w", err)
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dialog store rows: %w", err)
	}

	// Return an empty slice (not nil) so the JSON response is [] not null
	if msgs == nil {
		return []models.Message{}, nil
	}
	return msgs, nil
}

// UpsertConversation updates the per-user conversation index for a single owner.
// It is called twice per message (once for each participant) to keep the index
// sharded by owner_id — a classic fan-out-on-write pattern.
func (s *DialogStore) UpsertConversation(ctx context.Context, ownerID, peerID int64, msg models.Message) error {
	convID := conversationID(ownerID, peerID)

	_, err := s.db.Exec(ctx,
		`INSERT INTO conversations (owner_id, peer_id, conversation_id, last_message_id, last_message_text, last_message_from, last_message_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		 ON CONFLICT (owner_id, peer_id) DO UPDATE
		 SET conversation_id   = EXCLUDED.conversation_id,
		     last_message_id   = EXCLUDED.last_message_id,
		     last_message_text = EXCLUDED.last_message_text,
		     last_message_from = EXCLUDED.last_message_from,
		     last_message_at   = EXCLUDED.last_message_at,
		     updated_at        = now()`,
		ownerID, peerID, convID, msg.ID, msg.Text, msg.FromUserID, msg.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("dialog store upsert conversation: %w", err)
	}
	return nil
}

// ListConversations returns all conversations for the given owner,
// ordered by the most recent message first.
// Because the table is sharded by owner_id, this is a single-shard query.
func (s *DialogStore) ListConversations(ctx context.Context, ownerID int64) ([]models.Conversation, error) {
	rows, err := s.db.Query(ctx,
		`SELECT owner_id, peer_id, conversation_id, last_message_id, last_message_text, last_message_from, last_message_at, updated_at
		 FROM conversations
		 WHERE owner_id = $1
		 ORDER BY last_message_at DESC NULLS LAST, updated_at DESC`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("dialog store list conversations: %w", err)
	}
	defer rows.Close()

	var convs []models.Conversation
	for rows.Next() {
		var c models.Conversation
		if err := rows.Scan(&c.OwnerID, &c.PeerID, &c.ConversationID, &c.LastMessageID, &c.LastMessageText, &c.LastMessageFrom, &c.LastMessageAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("dialog store scan conversation: %w", err)
		}
		convs = append(convs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dialog store conversation rows: %w", err)
	}

	if convs == nil {
		return []models.Conversation{}, nil
	}
	return convs, nil
}

// parseUserID parses a user ID string into an int64.
func parseUserID(s string) (int64, error) {
	return strconv.ParseInt(s, 10, 64)
}

// ensure compile-time that pgx.ErrNoRows is importable (used in future extensions)
var _ = pgx.ErrNoRows
