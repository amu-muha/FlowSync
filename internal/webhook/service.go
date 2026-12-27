package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"flowsync/internal/database/db"
	"flowsync/internal/order"
)

var (
	ErrInvalidSignature = errors.New("invalid webhook signature")
	ErrNotFound         = errors.New("webhook event not found")
	ErrInvalidPayload   = errors.New("invalid webhook payload")
)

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

// PaymentWebhookPayload represents an incoming payment provider webhook.
type PaymentWebhookPayload struct {
	Provider        string `json:"provider"`
	ExternalEventID string `json:"externalEventId"`
	EventType       string `json:"eventType"`
	Data            struct {
		OrderID uuid.UUID `json:"orderId"`
		Status  string    `json:"status"`
	} `json:"data"`
}

// WebhookEventDTO is the API representation of a stored webhook event.
type WebhookEventDTO struct {
	ID              uuid.UUID       `json:"id"`
	Provider        string          `json:"provider"`
	ExternalEventID string          `json:"externalEventId"`
	EventType       string          `json:"eventType"`
	Payload         json.RawMessage `json:"payload"`
	SignatureValid  bool            `json:"signatureValid"`
	Status          string          `json:"status"`
	ReceivedAt      time.Time       `json:"receivedAt"`
	ProcessedAt     *time.Time      `json:"processedAt,omitempty"`
}

// ReceiveResult describes the outcome of ingesting a payment webhook.
type ReceiveResult struct {
	WebhookID uuid.UUID `json:"webhookId,omitempty"`
	Status    string    `json:"status"`
	Duplicate bool      `json:"duplicate"`
}

// Service handles webhook signature verification, idempotent storage, and listing.
type Service struct {
	store   TxStore
	queries db.Querier
	secret  string
}

// NewService creates a webhook Service.
func NewService(store TxStore, queries db.Querier, secret string) *Service {
	return &Service{store: store, queries: queries, secret: secret}
}

// VerifySignature checks an HMAC-SHA256 signature (with optional "sha256=" prefix).
func VerifySignature(secret string, body []byte, signatureHeader string) bool {
	if secret == "" || signatureHeader == "" {
		return false
	}
	sigHex := strings.TrimSpace(strings.TrimPrefix(signatureHeader, "sha256="))
	provided, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := mac.Sum(nil)
	return hmac.Equal(provided, expected)
}

// ReceivePayment verifies the HMAC signature, stores the webhook idempotently, and emits an outbox event if applicable.
func (s *Service) ReceivePayment(ctx context.Context, rawBody []byte, signature string) (*ReceiveResult, error) {
	if !VerifySignature(s.secret, rawBody, signature) {
		return nil, ErrInvalidSignature
	}

	var payload PaymentWebhookPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		return nil, ErrInvalidPayload
	}
	if strings.TrimSpace(payload.Provider) == "" {
		payload.Provider = "payment-gateway"
	}
	if strings.TrimSpace(payload.ExternalEventID) == "" || strings.TrimSpace(payload.EventType) == "" {
		return nil, ErrInvalidPayload
	}

	var result ReceiveResult
	err := s.store.WithTx(ctx, func(qtx db.Querier) error {
		rec, err := qtx.InsertWebhookEvent(ctx, db.InsertWebhookEventParams{
			Provider:        payload.Provider,
			ExternalEventID: payload.ExternalEventID,
			EventType:       payload.EventType,
			Payload:         rawBody,
			SignatureValid:  true,
			Status:          "RECEIVED",
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				result = ReceiveResult{Status: "DUPLICATE", Duplicate: true}
				return nil
			}
			return fmt.Errorf("insert webhook event: %w", err)
		}

		if payload.Data.OrderID != uuid.Nil && (payload.EventType == "payment.succeeded" || payload.EventType == "payment.failed") {
			outboxBody, err := order.BuildOutboxPayload(payload.EventType, map[string]any{
				"orderId":         payload.Data.OrderID,
				"externalEventId": payload.ExternalEventID,
				"provider":        payload.Provider,
				"paymentStatus":   payload.Data.Status,
			})
			if err != nil {
				return err
			}
			if _, err := qtx.CreateOutboxEvent(ctx, db.CreateOutboxEventParams{
				AggregateID: payload.Data.OrderID,
				EventType:   payload.EventType,
				Payload:     outboxBody,
			}); err != nil {
				return fmt.Errorf("create webhook outbox event: %w", err)
			}
		}

		if err := qtx.MarkWebhookEventStatus(ctx, db.MarkWebhookEventStatusParams{
			ID:     rec.ID,
			Status: "PROCESSED",
		}); err != nil {
			return fmt.Errorf("mark webhook processed: %w", err)
		}

		result = ReceiveResult{
			WebhookID: rec.ID,
			Status:    "PROCESSED",
			Duplicate: false,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// ListEvents returns paginated webhook events for ADMIN monitoring.
func (s *Service) ListEvents(ctx context.Context, limit, offset int32) ([]WebhookEventDTO, error) {
	rows, err := s.queries.ListWebhookEvents(ctx, db.ListWebhookEventsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list webhook events: %w", err)
	}
	out := make([]WebhookEventDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapWebhookDTO(r))
	}
	return out, nil
}

// GetEvent returns a single webhook event by ID.
func (s *Service) GetEvent(ctx context.Context, id uuid.UUID) (*WebhookEventDTO, error) {
	r, err := s.queries.GetWebhookEventByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get webhook event: %w", err)
	}
	dto := mapWebhookDTO(r)
	return &dto, nil
}

func mapWebhookDTO(r db.WebhookEvent) WebhookEventDTO {
	var processedAt *time.Time
	if r.ProcessedAt.Valid {
		t := r.ProcessedAt.Time
		processedAt = &t
	}
	return WebhookEventDTO{
		ID:              r.ID,
		Provider:        r.Provider,
		ExternalEventID: r.ExternalEventID,
		EventType:       r.EventType,
		Payload:         r.Payload,
		SignatureValid:  r.SignatureValid,
		Status:          r.Status,
		ReceivedAt:      r.ReceivedAt,
		ProcessedAt:     processedAt,
	}
}

