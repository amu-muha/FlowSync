package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration for the API and background workers.
type Config struct {
	AppEnv                  string
	APIPort                 string
	DatabaseURL             string
	RabbitMQURL             string
	JWTSecret               string
	JWTAccessTTL            time.Duration
	JWTRefreshTTL           time.Duration
	PaymentWebhookSecret    string
	OutboxPollInterval      time.Duration
	WorkerHeartbeatInterval time.Duration
	MaxRetryAttempts        int
}

// Load reads configuration from environment variables with sensible development defaults.
func Load() (*Config, error) {
	accessTTL, err := parseDuration("JWT_ACCESS_TTL", 15*time.Minute)
	if err != nil {
		return nil, err
	}
	refreshTTL, err := parseDuration("JWT_REFRESH_TTL", 168*time.Hour)
	if err != nil {
		return nil, err
	}
	outboxInterval, err := parseDuration("OUTBOX_POLL_INTERVAL", 500*time.Millisecond)
	if err != nil {
		return nil, err
	}
	heartbeatInterval, err := parseDuration("WORKER_HEARTBEAT_INTERVAL", 5*time.Second)
	if err != nil {
		return nil, err
	}
	maxRetries, err := parseInt("MAX_RETRY_ATTEMPTS", 5)
	if err != nil {
		return nil, err
	}

	return &Config{
		AppEnv:                  getEnv("APP_ENV", "development"),
		APIPort:                 getEnv("API_PORT", "8080"),
		DatabaseURL:             getEnv("DATABASE_URL", "postgres://flowsync:flowsync@localhost:5432/flowsync?sslmode=disable"),
		RabbitMQURL:             getEnv("RABBITMQ_URL", "amqp://flowsync:flowsync@localhost:5672/"),
		JWTSecret:               getEnv("JWT_SECRET", "change-me-in-production-super-secret-key"),
		JWTAccessTTL:            accessTTL,
		JWTRefreshTTL:           refreshTTL,
		PaymentWebhookSecret:    getEnv("PAYMENT_WEBHOOK_SECRET", "change-me-webhook-secret"),
		OutboxPollInterval:      outboxInterval,
		WorkerHeartbeatInterval: heartbeatInterval,
		MaxRetryAttempts:        maxRetries,
	}, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseDuration(key string, fallback time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid duration for %s: %w", key, err)
	}
	return d, nil
}

func parseInt(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s: %w", key, err)
	}
	return n, nil
}

