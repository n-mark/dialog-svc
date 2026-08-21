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

	// Health endpoint for Docker healthcheck.
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	})

	// Public API (versioned)
	// Dialog routes — sharded via Citus
	// POST /api/v1/dialog/{user_id}/send
	// GET  /api/v1/dialog/{user_id}/list
	mux.Handle("/api/v1/dialog/", s.dialogHandler)

	// Conversation list — single-shard index by owner_id.
	// GET /api/v1/conversations
	mux.Handle("/api/v1/conversations", s.dialogHandler)

	// WebSocket endpoint — live delivery of incoming messages.
	mux.Handle("/api/v1/ws", s.wsHandler)

	// Prometheus metrics endpoint.
	mux.Handle("/metrics", s.metricsHandler)

	return metrics.Middleware(mux)
}
