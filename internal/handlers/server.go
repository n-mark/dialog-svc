package handlers

import (
	"net/http"

	"example.com/highload/dialog-svc/internal/metrics"
)

type Server struct {
	dialogHandler  *DialogHandler
}

func NewServer(dialogService DialogService) *Server {
	return &Server{
		dialogHandler:  NewDialogHandler(dialogService),
	}
}

func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()

	// Dialog routes — sharded via Citus
	// POST /dialog/{user_id}/send
	// GET  /dialog/{user_id}/list
	mux.Handle("/dialog/", s.dialogHandler)

	return metrics.Middleware(mux)
}
