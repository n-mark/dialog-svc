package handlers

import (
	"net/http"

	"example.com/highload/dialog-svc/internal/metrics"
)

type Server struct {
	dialogHandler  *DialogHandler
	wsHandler      http.Handler
	metricsHandler http.Handler
}

func NewServer(dialogService DialogService, wsHandler http.Handler) *Server {
	return &Server{
		dialogHandler:  NewDialogHandler(dialogService),
		wsHandler:      wsHandler,
		metricsHandler: metrics.Handler(),
	}
}

func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()

	// Dialog routes — sharded via Citus
	// POST /dialog/{user_id}/send
	// GET  /dialog/{user_id}/list
	mux.Handle("/dialog/", s.dialogHandler)

	// Conversation list — single-shard index by owner_id.
	// GET /conversations
	mux.Handle("/conversations", s.dialogHandler)

	// WebSocket endpoint — live delivery of incoming messages.
	mux.Handle("/ws", s.wsHandler)

	// Prometheus metrics endpoint.
	mux.Handle("/metrics", s.metricsHandler)

	return metrics.Middleware(mux)
}
