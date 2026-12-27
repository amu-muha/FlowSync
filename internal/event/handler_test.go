package event

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"flowsync/internal/database/db"
)

type fakeQuerier struct {
	db.Querier
	events    []db.Event
	dlq       map[uuid.UUID]db.DeadLetterEvent
	outboxCnt int
	deletedID uuid.UUID
}

func (q *fakeQuerier) ListEvents(_ context.Context, _ db.ListEventsParams) ([]db.Event, error) {
	return q.events, nil
}

func (q *fakeQuerier) MarkEventForRetry(_ context.Context, id uuid.UUID) (db.Event, error) {
	for _, ev := range q.events {
		if ev.ID == id && ev.Status == "FAILED" {
			ev.Status = "PENDING"
			return ev, nil
		}
	}
	return db.Event{}, pgx.ErrNoRows
}

func (q *fakeQuerier) CreateOutboxEvent(_ context.Context, arg db.CreateOutboxEventParams) (db.OutboxEvent, error) {
	q.outboxCnt++
	return db.OutboxEvent{ID: uuid.New(), EventType: arg.EventType}, nil
}

func (q *fakeQuerier) GetDeadLetterEventByID(_ context.Context, id uuid.UUID) (db.DeadLetterEvent, error) {
	if dl, ok := q.dlq[id]; ok {
		return dl, nil
	}
	return db.DeadLetterEvent{}, pgx.ErrNoRows
}

func (q *fakeQuerier) MarkDeadLetterReplayed(_ context.Context, id uuid.UUID) (db.DeadLetterEvent, error) {
	dl := q.dlq[id]
	dl.ReplayedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	q.dlq[id] = dl
	return dl, nil
}

func (q *fakeQuerier) DeleteDeadLetterEvent(_ context.Context, id uuid.UUID) (int64, error) {
	if _, ok := q.dlq[id]; !ok {
		return 0, nil
	}
	q.deletedID = id
	return 1, nil
}

type fakeStore struct {
	q *fakeQuerier
}

func (s *fakeStore) WithTx(_ context.Context, fn func(qtx db.Querier) error) error {
	return fn(s.q)
}

func TestEventRetryAndDLQReplay(t *testing.T) {
	failedID := uuid.New()
	dlqID := uuid.New()
	orderID := uuid.New()

	q := &fakeQuerier{
		events: []db.Event{{
			ID:          failedID,
			EventID:     "evt_1",
			EventType:   "OrderCreated",
			AggregateID: orderID,
			Status:      "FAILED",
			Payload:     []byte(`{"eventId":"evt_1","data":{"orderId":"` + orderID.String() + `"}}`),
		}},
		dlq: map[uuid.UUID]db.DeadLetterEvent{
			dlqID: {
				ID:              dlqID,
				OriginalEventID: "evt_dlq_1",
				EventType:       "OrderConfirmed",
				QueueName:       "email.queue",
				Payload:         []byte(`{"eventId":"evt_dlq_1","data":{"orderId":"` + orderID.String() + `"}}`),
			},
		},
	}

	h := NewHandler(&fakeStore{q: q}, q)
	r := chi.NewRouter()
	r.Post("/events/{id}/retry", h.RetryEvent)
	r.Post("/dead-letters/{id}/replay", h.ReplayDeadLetter)
	r.Delete("/dead-letters/{id}", h.DeleteDeadLetter)

	// Retry failed event -> 200 and enqueued to outbox
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/events/"+failedID.String()+"/retry", nil))
	if rec.Code != http.StatusOK || q.outboxCnt != 1 {
		t.Fatalf("retry failed: status=%d outbox=%d", rec.Code, q.outboxCnt)
	}

	// Replay DLQ -> 200, enqueued to outbox, replayedAt set
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dead-letters/"+dlqID.String()+"/replay", nil))
	if rec.Code != http.StatusOK || q.outboxCnt != 2 || !q.dlq[dlqID].ReplayedAt.Valid {
		t.Fatalf("replay failed: status=%d outbox=%d replayed=%v", rec.Code, q.outboxCnt, q.dlq[dlqID].ReplayedAt.Valid)
	}

	// Delete DLQ -> 200
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/dead-letters/"+dlqID.String(), nil))
	if rec.Code != http.StatusOK || q.deletedID != dlqID {
		t.Fatalf("delete dlq failed: status=%d", rec.Code)
	}
}

