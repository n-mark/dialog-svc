package services

import (
	"context"
	"errors"
	"fmt"

	"example.com/highload/dialog-svc/internal/models"
	"example.com/highload/dialog-svc/internal/store"
	ws "example.com/highload/dialog-svc/internal/websocket"
	"github.com/google/uuid"
)

var ErrEmptyMessage = errors.New("message text cannot be empty")

// Broadcaster доставляет WebSocket-события получателям.
type Broadcaster interface {
	Push(userID uuid.UUID, event ws.Event) error
}

// DialogService handles business logic for the dialog subsystem.
type DialogService struct {
	dialogStore *store.DialogStore
	broadcaster Broadcaster
}

func NewDialogService(dialogStore *store.DialogStore, broadcaster Broadcaster) *DialogService {
	return &DialogService{dialogStore: dialogStore, broadcaster: broadcaster}
}

// Send validates and persists a message from fromUserID to toUserID.
func (s *DialogService) Send(ctx context.Context, fromUserID, toUserID uuid.UUID, dto models.SendMessageDTO) (models.GetMessageDTO, error) {
	if dto.Text == "" {
		return models.GetMessageDTO{}, ErrEmptyMessage
	}

	if fromUserID == toUserID {
		return models.GetMessageDTO{}, fmt.Errorf("cannot send message to yourself")
	}

	msg, err := s.dialogStore.Send(ctx, fromUserID, toUserID, dto.Text)
	if err != nil {
		return models.GetMessageDTO{}, err
	}

	msgDTO := models.GetMessageDTO{
		ID:         msg.ID,
		FromUserID: msg.FromUserID,
		ToUserID:   msg.ToUserID,
		Text:       msg.Text,
		CreatedAt:  msg.CreatedAt,
	}

	// После успешного сохранения пытаемся доставить сообщение получателю
	// через WebSocket. Это at-most-once live-доставка; если получатель
	// offline или на другой реплике, сообщение не теряется — его можно
	// забрать через GET /dialog/{user_id}/list.
	if s.broadcaster != nil {
		event, err := ws.NewEvent(ws.EventMessageNew, ws.MessageNewPayload{Message: msgDTO})
		if err == nil {
			_ = s.broadcaster.Push(toUserID, event)
		}
	}

	return msgDTO, nil
}

// List returns all messages in the conversation between userA and userB.
func (s *DialogService) List(ctx context.Context, userA, userB uuid.UUID) ([]models.GetMessageDTO, error) {
	msgs, err := s.dialogStore.List(ctx, userA, userB)
	if err != nil {
		return nil, err
	}

	dtos := make([]models.GetMessageDTO, 0, len(msgs))
	for _, m := range msgs {
		dtos = append(dtos, models.GetMessageDTO{
			ID:         m.ID,
			FromUserID: m.FromUserID,
			ToUserID:   m.ToUserID,
			Text:       m.Text,
			CreatedAt:  m.CreatedAt,
		})
	}
	return dtos, nil
}
