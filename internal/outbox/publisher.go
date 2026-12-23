package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/rabbitmq"
)

// BrokerPublisher publishes event payloads to the message broker.
type BrokerPublisher interface {
	Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error
}

// BatchStore executes an outbox polling batch inside a database transaction.
type BatchStore interface {
	WithOutboxBatch(ctx context.Context, limit int32, fn func(qtx db.Querier, events []db.OutboxEvent) error) error
}

type pgxBatchStore struct {
	pool *pgxpool.Pool
}

// NewPGXStore creates a PostgreSQL-backed BatchStore.
func NewPGXStore(pool *pgxpool.Pool) BatchStore {
	return &pgxBatchStore{pool: pool}
}

func (s *pgxBatchStore) WithOutboxBatch(ctx context.Context, limit int32, fn func(qtx db.Querier, events []db.OutboxEvent) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := db.New(tx)
	events, err := qtx.FetchUnpublishedOutboxEvents(ctx, limit)
	if err != nil {
		return fmt.Errorf("fetch unpublished outbox events: %w", err)
	}
	if len(events) == 0 {
		return nil
	}

	if err := fn(qtx, events); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit outbox batch: %w", err)
	}
	return nil
}

// Publisher polls unpublished outbox_events and relays them to RabbitMQ.
type Publisher struct {
	store        BatchStore
	broker       BrokerPublisher
	pollInterval time.Duration
	batchSize    int32
	logger       *slog.Logger
}

// NewPublisher creates a new outbox Publisher.
func NewPublisher(store BatchStore, broker BrokerPublisher, pollInterval time.Duration, batchSize int32, logger *slog.Logger) *Publisher {
	if batchSize <= 0 {
		batchSize = 50
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Publisher{
		store:        store,
		broker:       broker,
		pollInterval: pollInterval,
		batchSize:    batchSize,
		logger:       logger,
	}
}

// Run polls and publishes outbox events until ctx is cancelled.
func (p *Publisher) Run(ctx context.Context) error {
	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()

	p.logger.Info("outbox publisher started", "poll_interval", p.pollInterval, "batch_size", p.batchSize)

	for {
		if _, err := p.ProcessBatch(ctx); err != nil && ctx.Err() == nil {
			p.logger.Error("outbox batch failed", "error", err)
		}

		select {
		case <-ctx.Done():
			p.logger.Info("outbox publisher stopping")
			return nil
		case <-ticker.C:
		}
	}
}

// ProcessBatch fetches one batch of unpublished outbox events and publishes each to RabbitMQ.
// Returns the number of events successfully published.
func (p *Publisher) ProcessBatch(ctx context.Context) (int, error) {
	published := 0
	err := p.store.WithOutboxBatch(ctx, p.batchSize, func(qtx db.Querier, events []db.OutboxEvent) error {
		for _, ev := range events {
			pubErr := p.broker.Publish(ctx, rabbitmq.ExchangeOrders, ev.EventType, ev.Payload, nil)
			if pubErr != nil {
				p.logger.Warn("failed to publish outbox event", "outbox_id", ev.ID, "event_type", ev.EventType, "error", pubErr)
				if markErr := qtx.MarkOutboxEventFailed(ctx, db.MarkOutboxEventFailedParams{
					ID:        ev.ID,
					LastError: pgtype.Text{String: pubErr.Error(), Valid: true},
				}); markErr != nil {
					return fmt.Errorf("mark outbox failed %s: %w", ev.ID, markErr)
				}
				continue
			}

			if markErr := qtx.MarkOutboxEventPublished(ctx, ev.ID); markErr != nil {
				return fmt.Errorf("mark outbox published %s: %w", ev.ID, markErr)
			}
			published++
		}
		return nil
	})
	return published, err
}

