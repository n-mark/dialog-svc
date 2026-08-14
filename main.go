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
	"example.com/highload/dialog-svc/internal/websocket"
	"github.com/google/uuid"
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

	// WebSocket layer: in-memory Hub + broadcaster.
	// Если задан REDIS_ADDR — используем Redis Pub/Sub для доставки между репликами.
	// Иначе — локальный бродкастер (один инстанс или dev-режим).
	hub := websocket.NewHub()
	go hub.Run()

	var broadcaster services.Broadcaster
	var presenceRegistrar websocket.PresenceRegistrar

	if cfg.RedisAddr != "" {
		instanceID := cfg.InstanceID
		if instanceID == "" {
			instanceID = uuid.NewString()
		}
		slog.Info("using redis broadcaster", "instance_id", instanceID, "redis_addr", cfg.RedisAddr)
		rb := websocket.NewRedisBroadcaster(instanceID, hub, cfg.RedisAddr, cfg.RedisPassword)
		rb.Run()
		broadcaster = rb
		presenceRegistrar = rb
	} else {
		slog.Info("using local broadcaster")
		broadcaster = websocket.NewLocalBroadcaster(hub)
	}

	dialogService := services.NewDialogService(dialogStore, broadcaster)

	wsHandler := websocket.NewHandler(hub, presenceRegistrar)
	server := handlers.NewServer(dialogService, wsHandler)

	log.Printf("listening on %s", cfg.ServerAddr)
	if err := http.ListenAndServe(cfg.ServerAddr, server.Router()); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
