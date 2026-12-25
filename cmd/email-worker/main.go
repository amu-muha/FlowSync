package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"flowsync/internal/config"
	"flowsync/internal/database"
	"flowsync/internal/database/db"
	"flowsync/internal/notification"
	"flowsync/internal/rabbitmq"
	"flowsync/internal/worker"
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

	hostname, _ := os.Hostname()
	workerID := fmt.Sprintf("email-worker-%s-%d", hostname, os.Getpid())

	sender := &notification.SimulatedSender{
		SimulateFailure: os.Getenv("EMAIL_SIMULATE_FAILURE") == "true",
		Logger:          logger,
	}
	proc := notification.NewEmailProcessor(notification.NewPGXStore(pool), sender, logger)

	runner := worker.NewRunner(worker.Config{
		WorkerID:          workerID,
		WorkerType:        "email",
		QueueName:         rabbitmq.QueueEmail,
		Prefetch:          10,
		HeartbeatInterval: cfg.WorkerHeartbeatInterval,
		MaxRetries:        cfg.MaxRetryAttempts,
	}, mq, db.New(pool), proc.HandleMessage, logger)

	if err := runner.Run(ctx); err != nil {
		logger.Error("email worker exited with error", "error", err)
		os.Exit(1)
	}
}
