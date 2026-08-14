package config

import (
	"fmt"
	"os"
)

type Config struct {
	ServerAddr string

	// Citus coordinator — separate connection used only for the dialog subsystem
	CitusHost     string
	CitusPort     string
	CitusDB       string
	CitusUser     string
	CitusPassword string

	// Redis — используется для Pub/Sub между репликами и presence.
	// Если RedisAddr пустой, сервис работает в локальном (single-instance) режиме.
	RedisAddr     string
	RedisPassword string

	// InstanceID — идентификатор реплики для Redis Pub/Sub.
	// Если не задан, генерируется UUID при старте.
	InstanceID string
}

func Load() Config {
	cfg := Config{
		ServerAddr:    getEnv("SERVER_ADDR", ":8080"),
		CitusHost:     getEnv("CITUS_HOST", "localhost"),
		CitusPort:     getEnv("CITUS_PORT", "5435"),
		CitusDB:       getEnv("CITUS_DB", "social_dialogs"),
		CitusUser:     getEnv("CITUS_USER", "citus_user"),
		CitusPassword: getEnv("CITUS_PASSWORD", "citus_pass"),
		RedisAddr:     getEnv("REDIS_ADDR", ""),
		RedisPassword: getEnv("REDIS_PASSWORD", ""),
		InstanceID:    getEnv("INSTANCE_ID", ""),
	}

	return cfg
}

// CitusDSN returns the connection string for the Citus coordinator.
func (c Config) CitusDSN() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=disable",
		c.CitusUser, c.CitusPassword, c.CitusHost, c.CitusPort, c.CitusDB,
	)
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
