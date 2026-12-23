package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"flowsync/internal/config"
	"flowsync/internal/database"
	"flowsync/internal/outbox"
	"flowsync/internal/rabbitmq"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	mq, err := rabbitmq.Connect(cfg.RabbitMQURL)
	if err != nil {
		logger.Error("failed to connect to rabbitmq", "error", err)
		os.Exit(1)
	}
	defer func() { _ = mq.Close() }()

	pub := outbox.NewPublisher(outbox.NewPGXStore(pool), mq, cfg.OutboxPollInterval, 50, logger)
	if err := pub.Run(ctx); err != nil {
		logger.Error("outbox publisher exited with error", "error", err)
		os.Exit(1)
	}
}
