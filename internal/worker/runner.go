package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/rabbitmq"
)

// MessageHandler processes a single AMQP delivery. Returning an error triggers retry/DLQ routing.
type MessageHandler func(ctx context.Context, msg amqp.Delivery) error

// Config configures a background worker runner.
type Config struct {
	WorkerID          string
	WorkerType        string
	QueueName         string
	Prefetch          int
	HeartbeatInterval time.Duration
	MaxRetries        int
}

// Runner manages RabbitMQ consumption, heartbeats, retries/DLQ, and graceful shutdown.
type Runner struct {
	cfg        Config
	mq         *rabbitmq.Client
	queries    db.Querier
	dispatcher *RetryDispatcher
	handler    MessageHandler
	logger     *slog.Logger

	processedCount atomic.Int64
	failedCount    atomic.Int64
}

// NewRunner creates a worker Runner.
func NewRunner(cfg Config, mq *rabbitmq.Client, queries db.Querier, handler MessageHandler, logger *slog.Logger) *Runner {
	if cfg.Prefetch <= 0 {
		cfg.Prefetch = 10
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 5 * time.Second
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 5
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &Runner{
		cfg:        cfg,
		mq:         mq,
		queries:    queries,
		dispatcher: NewRetryDispatcher(mq, queries, cfg.MaxRetries, logger),
		handler:    handler,
		logger:     logger,
	}
}

// Run starts consuming from the configured queue and publishing heartbeats until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) error {
	ch, err := r.mq.NewConsumerChannel(r.cfg.Prefetch)
	if err != nil {
		return fmt.Errorf("create consumer channel: %w", err)
	}
	defer func() { _ = ch.Close() }()

	deliveries, err := ch.Consume(r.cfg.QueueName, r.cfg.WorkerID, false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %s: %w", r.cfg.QueueName, err)
	}

	r.logger.Info("worker started", "worker_id", r.cfg.WorkerID, "worker_type", r.cfg.WorkerType, "queue", r.cfg.QueueName)

	var wg sync.WaitGroup
	hbCtx, stopHB := context.WithCancel(context.Background())
	defer stopHB()

	wg.Add(1)
	go func() {
		defer wg.Done()
		r.heartbeatLoop(hbCtx)
	}()

	for {
		select {
		case <-ctx.Done():
			r.logger.Info("worker shutting down gracefully", "worker_id", r.cfg.WorkerID)
			_ = ch.Cancel(r.cfg.WorkerID, false)
			stopHB()
			wg.Wait()
			r.markOffline()
			return nil

		case msg, ok := <-deliveries:
			if !ok {
				stopHB()
				wg.Wait()
				r.markOffline()
				return fmt.Errorf("delivery channel closed for queue %s", r.cfg.QueueName)
			}
			r.processDelivery(ctx, msg)
		}
	}
}

func (r *Runner) processDelivery(ctx context.Context, msg amqp.Delivery) {
	if err := r.handler(ctx, msg); err != nil {
		r.failedCount.Add(1)
		if handleErr := r.dispatcher.HandleFailure(ctx, r.cfg.QueueName, msg, err); handleErr != nil {
			r.logger.Error("retry/dlq dispatch failed; nacking with requeue", "error", handleErr)
			_ = msg.Nack(false, true)
			return
		}
		_ = msg.Ack(false)
		return
	}

	r.processedCount.Add(1)
	_ = msg.Ack(false)
}

func (r *Runner) heartbeatLoop(ctx context.Context) {
	if r.queries == nil {
		return
	}
	r.sendHeartbeat(ctx)

	ticker := time.NewTicker(r.cfg.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.sendHeartbeat(ctx)
		}
	}
}

func (r *Runner) sendHeartbeat(ctx context.Context) {
	meta, _ := json.Marshal(map[string]any{"queue": r.cfg.QueueName})
	hbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	if err := r.queries.UpsertWorkerHeartbeat(hbCtx, db.UpsertWorkerHeartbeatParams{
		WorkerID:       r.cfg.WorkerID,
		WorkerType:     r.cfg.WorkerType,
		ProcessedCount: r.processedCount.Load(),
		FailedCount:    r.failedCount.Load(),
		Metadata:       meta,
	}); err != nil {
		r.logger.Warn("worker heartbeat failed", "worker_id", r.cfg.WorkerID, "error", err)
	}
}

func (r *Runner) markOffline() {
	if r.queries == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := r.queries.MarkWorkerOffline(ctx, r.cfg.WorkerID); err != nil {
		r.logger.Warn("failed to mark worker offline", "worker_id", r.cfg.WorkerID, "error", err)
	}
}

