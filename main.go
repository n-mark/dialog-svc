package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"example.com/highload/dialog-svc/internal/config"
	"example.com/highload/dialog-svc/internal/handlers"
	"example.com/highload/dialog-svc/internal/services"
	"example.com/highload/dialog-svc/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func initLogger() {
	level := slog.LevelInfo
	if strings.ToLower(os.Getenv("LOG_LEVEL")) == "debug" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
	})))
}

func main() {
	initLogger()
	cfg := config.Load()

	// Citus — separate pool for the dialog/messaging subsystem
	citusPool, err := pgxpool.New(context.Background(), cfg.CitusDSN())
	if err != nil {
		log.Fatalf("failed to connect to Citus coordinator: %v", err)
	}
	defer citusPool.Close()

	if err := citusPool.Ping(context.Background()); err != nil {
		log.Fatalf("Citus coordinator is not reachable: %v", err)
	}
	log.Println("connected to Citus coordinator")

	dialogStore := store.NewDialogStore(citusPool)
	dialogService := services.NewDialogService(dialogStore)

	server := handlers.NewServer(dialogService)

	log.Printf("listening on %s", cfg.ServerAddr)
	if err := http.ListenAndServe(cfg.ServerAddr, server.Router()); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
