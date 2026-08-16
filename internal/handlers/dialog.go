package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"example.com/highload/dialog-svc/internal/models"
)

// DialogService is the interface the handler depends on.
type DialogService interface {
	Send(ctx context.Context, fromUserID, toUserID int64, dto models.SendMessageDTO) (models.GetMessageDTO, error)
	List(ctx context.Context, userA, userB int64) ([]models.GetMessageDTO, error)
	ListConversations(ctx context.Context, ownerID int64) ([]models.ConversationDTO, error)
}

// DialogHandler handles /dialog/{user_id}/send, /dialog/{user_id}/list and /conversations.
type DialogHandler struct {
	service DialogService
}

func NewDialogHandler(service DialogService) *DialogHandler {
	return &DialogHandler{service: service}
}

// ServeHTTP dispatches to Send, List or ListConversations based on the path.
// Routes registered in server.go:
//
//	POST /api/v1/dialog/{user_id}/send
//	GET  /api/v1/dialog/{user_id}/list
//	GET  /api/v1/conversations
func (h *DialogHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Dedicated route for the conversation list (single-shard index).
	if r.URL.Path == "/api/v1/conversations" {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.listConversations(w, r)
		return
	}

	// Extract the target user_id and action from the path.
	// Path format: /api/v1/dialog/<user_id>/<action>
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/dialog/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) != 2 {
		http.Error(w, "invalid path", http.StatusNotFound)
		return
	}

	targetUserIDStr := parts[0]
	action := parts[1]

	targetUserID, err := strconv.ParseInt(targetUserIDStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid user_id in path", http.StatusBadRequest)
		return
	}

	switch action {
	case "send":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.send(w, r, targetUserID)
	case "list":
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.list(w, r, targetUserID)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// send handles POST /dialog/{user_id}/send
func (h *DialogHandler) send(w http.ResponseWriter, r *http.Request, toUserID int64) {
	requestId := r.Header.Get("X-Request-ID")
	slog.Info("SEND MESSAGE ENDPOINT INVOKED", "REQUEST-ID", requestId)
	senderStr, ok := ownerIDFromRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	fromUserID, err := strconv.ParseInt(senderStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid authenticated user id", http.StatusUnauthorized)
		return
	}

	var dto models.SendMessageDTO
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	msg, err := h.service.Send(r.Context(), fromUserID, toUserID, dto)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	writeJSON(w, http.StatusCreated, msg)
}

// list handles GET /dialog/{user_id}/list
func (h *DialogHandler) list(w http.ResponseWriter, r *http.Request, otherUserID int64) {
	requestId := r.Header.Get("X-Request-ID")
	slog.Info("MESSAGELIST ENDPOINT INVOKED", "REQUEST-ID", requestId)
	requesterStr, ok := ownerIDFromRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	requesterID, err := strconv.ParseInt(requesterStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid authenticated user id", http.StatusUnauthorized)
		return
	}

	msgs, err := h.service.List(r.Context(), requesterID, otherUserID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, msgs)
}

// listConversations handles GET /conversations
func (h *DialogHandler) listConversations(w http.ResponseWriter, r *http.Request) {
	requestId := r.Header.Get("X-Request-ID")
	slog.Info("CONVERSATION LIST ENDPOINT INVOKED", "REQUEST-ID", requestId)
	requesterStr, ok := ownerIDFromRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	requesterID, err := strconv.ParseInt(requesterStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid authenticated user id", http.StatusUnauthorized)
		return
	}

	convs, err := h.service.ListConversations(r.Context(), requesterID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, convs)
}

func ownerIDFromRequest(r *http.Request) (string, bool) {
	raw := r.Header.Get("X-User-Id")
	if raw == "" {
		raw = r.Header.Get("X-User-ID")
	}
	if raw == "" {
		return "", false
	}
	return raw, true
}
