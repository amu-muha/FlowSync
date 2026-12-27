package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"flowsync/internal/database/db"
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

// EventDTO represents an event processing record.
type EventDTO struct {
	ID           uuid.UUID       `json:"id"`
	EventID      string          `json:"eventId"`
	EventType    string          `json:"eventType"`
	AggregateID  uuid.UUID       `json:"aggregateId"`
	ConsumerName string          `json:"consumerName"`
	Payload      json.RawMessage `json:"payload"`
	Status       string          `json:"status"`
	ErrorMessage *string         `json:"errorMessage,omitempty"`
	AttemptCount int32           `json:"attemptCount"`
	ProcessedAt  *time.Time      `json:"processedAt,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
}

// DeadLetterDTO represents a dead-lettered event record.
type DeadLetterDTO struct {
	ID              uuid.UUID       `json:"id"`
	OriginalEventID string          `json:"originalEventId"`
	EventType       string          `json:"eventType"`
	QueueName       string          `json:"queueName"`
	Payload         json.RawMessage `json:"payload"`
	FailureReason   string          `json:"failureReason"`
	AttemptCount    int32           `json:"attemptCount"`
	ReplayedAt      *time.Time      `json:"replayedAt,omitempty"`
	CreatedAt       time.Time       `json:"createdAt"`
}

// Handler exposes ADMIN endpoints for events and dead-letter queue management.
type Handler struct {
	store   TxStore
	queries db.Querier
}

// NewHandler creates an event & DLQ HTTP Handler.
func NewHandler(store TxStore, queries db.Querier) *Handler {
	return &Handler{store: store, queries: queries}
}

// ListEvents handles GET /api/v1/events.
func (h *Handler) ListEvents(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	statusFilter := r.URL.Query().Get("status")
	h.listEventsWithStatus(w, r, statusFilter, limit, offset)
}

// ListFailedEvents handles GET /api/v1/events/failed.
func (h *Handler) ListFailedEvents(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	h.listEventsWithStatus(w, r, "FAILED", limit, offset)
}

func (h *Handler) listEventsWithStatus(w http.ResponseWriter, r *http.Request, statusFilter string, limit, offset int32) {
	rows, err := h.queries.ListEvents(r.Context(), db.ListEventsParams{
		Column1: statusFilter,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list events", nil)
		return
	}
	out := make([]EventDTO, 0, len(rows))
	for _, ev := range rows {
		out = append(out, mapEventDTO(ev))
	}
	writeJSON(w, http.StatusOK, true, "events retrieved", out)
}

// GetEvent handles GET /api/v1/events/{id}.
func (h *Handler) GetEvent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid event id", nil)
		return
	}

	ev, err := h.queries.GetEventByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, false, "event not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to get event", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "event retrieved", mapEventDTO(ev))
}

// RetryEvent handles POST /api/v1/events/{id}/retry.
func (h *Handler) RetryEvent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid event id", nil)
		return
	}

	var retried db.Event
	err = h.store.WithTx(r.Context(), func(qtx db.Querier) error {
		ev, err := qtx.MarkEventForRetry(r.Context(), id)
		if err != nil {
			return err
		}
		if _, err := qtx.CreateOutboxEvent(r.Context(), db.CreateOutboxEventParams{
			AggregateID: ev.AggregateID,
			EventType:   ev.EventType,
			Payload:     ev.Payload,
		}); err != nil {
			return fmt.Errorf("requeue outbox event: %w", err)
		}
		retried = ev
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusConflict, false, "event not found or not in FAILED state", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to retry event", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "event queued for retry", mapEventDTO(retried))
}

// Statistics handles GET /api/v1/events/statistics.
func (h *Handler) Statistics(w http.ResponseWriter, r *http.Request) {
	stats, err := h.queries.GetEventStatistics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get event statistics", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "event statistics retrieved", stats)
}

// ListDeadLetters handles GET /api/v1/dead-letters.
func (h *Handler) ListDeadLetters(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	rows, err := h.queries.ListDeadLetterEvents(r.Context(), db.ListDeadLetterEventsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list dead-letter events", nil)
		return
	}
	out := make([]DeadLetterDTO, 0, len(rows))
	for _, dl := range rows {
		out = append(out, mapDeadLetterDTO(dl))
	}
	writeJSON(w, http.StatusOK, true, "dead-letter events retrieved", out)
}

// GetDeadLetter handles GET /api/v1/dead-letters/{id}.
func (h *Handler) GetDeadLetter(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid dead-letter id", nil)
		return
	}
	dl, err := h.queries.GetDeadLetterEventByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, false, "dead-letter event not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to get dead-letter event", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "dead-letter event retrieved", mapDeadLetterDTO(dl))
}

// ReplayDeadLetter handles POST /api/v1/dead-letters/{id}/replay.
// It preserves the original payload (including original_event_id) so consumer idempotency remains effective.
func (h *Handler) ReplayDeadLetter(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid dead-letter id", nil)
		return
	}

	var replayed db.DeadLetterEvent
	err = h.store.WithTx(r.Context(), func(qtx db.Querier) error {
		dl, err := qtx.GetDeadLetterEventByID(r.Context(), id)
		if err != nil {
			return err
		}

		aggID := extractAggregateID(dl.Payload)
		if _, err := qtx.CreateOutboxEvent(r.Context(), db.CreateOutboxEventParams{
			AggregateID: aggID,
			EventType:   dl.EventType,
			Payload:     dl.Payload,
		}); err != nil {
			return fmt.Errorf("enqueue replay outbox event: %w", err)
		}

		updated, err := qtx.MarkDeadLetterReplayed(r.Context(), id)
		if err != nil {
			return fmt.Errorf("mark dead-letter replayed: %w", err)
		}
		replayed = updated
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, false, "dead-letter event not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to replay dead-letter event", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "dead-letter event replayed", mapDeadLetterDTO(replayed))
}

// DeleteDeadLetter handles DELETE /api/v1/dead-letters/{id}.
func (h *Handler) DeleteDeadLetter(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid dead-letter id", nil)
		return
	}
	affected, err := h.queries.DeleteDeadLetterEvent(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to delete dead-letter event", nil)
		return
	}
	if affected == 0 {
		writeJSON(w, http.StatusNotFound, false, "dead-letter event not found", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "dead-letter event archived", nil)
}

func extractAggregateID(payload []byte) uuid.UUID {
	var parsed struct {
		Data struct {
			OrderID uuid.UUID `json:"orderId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &parsed); err == nil && parsed.Data.OrderID != uuid.Nil {
		return parsed.Data.OrderID
	}
	return uuid.New()
}

func mapEventDTO(ev db.Event) EventDTO {
	var errMsg *string
	if ev.ErrorMessage.Valid {
		errMsg = &ev.ErrorMessage.String
	}
	var processedAt *time.Time
	if ev.ProcessedAt.Valid {
		t := ev.ProcessedAt.Time
		processedAt = &t
	}
	return EventDTO{
		ID:           ev.ID,
		EventID:      ev.EventID,
		EventType:    ev.EventType,
		AggregateID:  ev.AggregateID,
		ConsumerName: ev.ConsumerName,
		Payload:      ev.Payload,
		Status:       ev.Status,
		ErrorMessage: errMsg,
		AttemptCount: ev.AttemptCount,
		ProcessedAt:  processedAt,
		CreatedAt:    ev.CreatedAt,
	}
}

func mapDeadLetterDTO(dl db.DeadLetterEvent) DeadLetterDTO {
	var replayedAt *time.Time
	if dl.ReplayedAt.Valid {
		t := dl.ReplayedAt.Time
		replayedAt = &t
	}
	return DeadLetterDTO{
		ID:              dl.ID,
		OriginalEventID: dl.OriginalEventID,
		EventType:       dl.EventType,
		QueueName:       dl.QueueName,
		Payload:         dl.Payload,
		FailureReason:   dl.FailureReason,
		AttemptCount:    dl.AttemptCount,
		ReplayedAt:      replayedAt,
		CreatedAt:       dl.CreatedAt,
	}
}

func parsePagination(r *http.Request) (limit, offset int32) {
	limit = 20
	offset = 0
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
		limit = int32(v)
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
		offset = int32(v)
	}
	return limit, offset
}

func writeJSON(w http.ResponseWriter, status int, success bool, message string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": success,
		"message": message,
		"data":    data,
	})
}

