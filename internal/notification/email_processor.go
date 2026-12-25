package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
)

const EmailConsumerName = "email-worker"

// TxStore runs a callback inside a database transaction.
type TxStore interface {
	WithTx(ctx context.Context, fn func(qtx db.Querier) error) error
}

type pgxTxStore struct {
	pool *pgxpool.Pool
}

// NewPGXStore creates a PostgreSQL-backed TxStore.
func NewPGXStore(pool *pgxpool.Pool) TxStore {
	return &pgxTxStore{pool: pool}
}

func (s *pgxTxStore) WithTx(ctx context.Context, fn func(qtx db.Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := fn(db.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// EmailSender delivers an email message.
type EmailSender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// SimulatedSender logs email delivery and can inject failures for testing retries/DLQ.
type SimulatedSender struct {
	SimulateFailure bool
	Logger          *slog.Logger
}

// Send simulates sending an email, returning an error when SimulateFailure is true.
func (s *SimulatedSender) Send(_ context.Context, to, subject, body string) error {
	if s.SimulateFailure {
		return errors.New("simulated email provider failure")
	}
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("simulated email sent", "to", to, "subject", subject, "body_bytes", len(body))
	return nil
}

type eventEnvelope struct {
	EventID    string          `json:"eventId"`
	EventType  string          `json:"eventType"`
	OccurredAt time.Time       `json:"occurredAt"`
	Data       json.RawMessage `json:"data"`
}

type orderEmailData struct {
	OrderID     uuid.UUID `json:"orderId"`
	UserID      uuid.UUID `json:"userId"`
	TotalAmount int64     `json:"totalAmount,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

// EmailProcessor consumes OrderConfirmed and OrderFailed events idempotently.
type EmailProcessor struct {
	store  TxStore
	sender EmailSender
	logger *slog.Logger
}

// NewEmailProcessor creates an EmailProcessor.
func NewEmailProcessor(store TxStore, sender EmailSender, logger *slog.Logger) *EmailProcessor {
	if logger == nil {
		logger = slog.Default()
	}
	return &EmailProcessor{store: store, sender: sender, logger: logger}
}

// HandleMessage processes an incoming email-queue delivery.
func (p *EmailProcessor) HandleMessage(ctx context.Context, msg amqp.Delivery) error {
	var env eventEnvelope
	if err := json.Unmarshal(msg.Body, &env); err != nil {
		return fmt.Errorf("unmarshal event envelope: %w", err)
	}
	if env.EventID == "" {
		return errors.New("missing eventId in envelope")
	}

	if env.EventType != "OrderConfirmed" && env.EventType != "OrderFailed" {
		p.logger.Warn("ignoring unsupported email event", "event_type", env.EventType, "event_id", env.EventID)
		return nil
	}

	var data orderEmailData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return fmt.Errorf("unmarshal %s data: %w", env.EventType, err)
	}

	duplicate := false
	err := p.store.WithTx(ctx, func(qtx db.Querier) error {
		_, err := qtx.InsertProcessedEventIfNotExists(ctx, db.InsertProcessedEventIfNotExistsParams{
			EventID:      env.EventID,
			EventType:    env.EventType,
			AggregateID:  data.OrderID,
			ConsumerName: EmailConsumerName,
			Payload:      msg.Body,
			Status:       "PROCESSED",
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				duplicate = true
				return nil
			}
			return fmt.Errorf("insert processed event: %w", err)
		}

		user, err := qtx.GetUserByID(ctx, data.UserID)
		if err != nil {
			return fmt.Errorf("lookup user %s: %w", data.UserID, err)
		}

		subject, body := buildEmailContent(env.EventType, user.FullName, data)
		if err := p.sender.Send(ctx, user.Email, subject, body); err != nil {
			// Returning error rolls back the events insert so retries can re-attempt delivery.
			return fmt.Errorf("send email for order %s: %w", data.OrderID, err)
		}

		return nil
	})

	if duplicate {
		p.logger.Info("skipping duplicate email event", "event_id", env.EventID, "order_id", data.OrderID)
		return nil
	}
	return err
}

func buildEmailContent(eventType, fullName string, data orderEmailData) (subject, body string) {
	if eventType == "OrderConfirmed" {
		subject = fmt.Sprintf("FlowSync: Order %s Confirmed", data.OrderID)
		body = fmt.Sprintf("Hi %s, your order %s (total: %d cents) is confirmed and being prepared.", fullName, data.OrderID, data.TotalAmount)
		return subject, body
	}
	subject = fmt.Sprintf("FlowSync: Order %s Failed", data.OrderID)
	body = fmt.Sprintf("Hi %s, unfortunately your order %s could not be fulfilled (%s).", fullName, data.OrderID, data.Reason)
	return subject, body
}
