package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"flowsync/internal/database/db"
)

type fakeQuerier struct {
	db.Querier
	duplicate bool
	events    []db.WebhookEvent
	byID      map[uuid.UUID]db.WebhookEvent
	outboxCnt int
}

func (q *fakeQuerier) InsertWebhookEvent(_ context.Context, arg db.InsertWebhookEventParams) (db.WebhookEvent, error) {
	if q.duplicate {
		return db.WebhookEvent{}, pgx.ErrNoRows
	}
	return db.WebhookEvent{
		ID:              uuid.New(),
		Provider:        arg.Provider,
		ExternalEventID: arg.ExternalEventID,
		EventType:       arg.EventType,
		Payload:         arg.Payload,
		SignatureValid:  arg.SignatureValid,
		Status:          arg.Status,
		ReceivedAt:      time.Now().UTC(),
	}, nil
}

func (q *fakeQuerier) CreateOutboxEvent(_ context.Context, arg db.CreateOutboxEventParams) (db.OutboxEvent, error) {
	q.outboxCnt++
	return db.OutboxEvent{ID: uuid.New(), EventType: arg.EventType}, nil
}

func (q *fakeQuerier) MarkWebhookEventStatus(_ context.Context, _ db.MarkWebhookEventStatusParams) error {
	return nil
}

func (q *fakeQuerier) ListWebhookEvents(_ context.Context, _ db.ListWebhookEventsParams) ([]db.WebhookEvent, error) {
	return q.events, nil
}

func (q *fakeQuerier) GetWebhookEventByID(_ context.Context, id uuid.UUID) (db.WebhookEvent, error) {
	if ev, ok := q.byID[id]; ok {
		return ev, nil
	}
	return db.WebhookEvent{}, pgx.ErrNoRows
}

type fakeStore struct {
	q *fakeQuerier
}

func (s *fakeStore) WithTx(_ context.Context, fn func(qtx db.Querier) error) error {
	return fn(s.q)
}

func signPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestReceivePaymentSignatureAndIdempotency(t *testing.T) {
	const secret = "webhook-test-secret"
	q := &fakeQuerier{}
	svc := NewService(&fakeStore{q: q}, q, secret)
	h := NewHandler(svc)

	body := []byte(`{"provider":"stripe","externalEventId":"wh_123","eventType":"payment.succeeded","data":{"orderId":"` + uuid.NewString() + `","status":"CONFIRMED"}}`)

	// 1. Invalid signature -> 401
	req := httptest.NewRequest(http.MethodPost, "/webhooks/payment", bytes.NewReader(body))
	req.Header.Set("X-Signature", "sha256=deadbeef")
	rec := httptest.NewRecorder()
	h.ReceivePayment(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d, want 401", rec.Code)
	}

	// 2. Valid signature -> 200 and outbox created
	req = httptest.NewRequest(http.MethodPost, "/webhooks/payment", bytes.NewReader(body))
	req.Header.Set("X-Signature", signPayload(secret, body))
	rec = httptest.NewRecorder()
	h.ReceivePayment(rec, req)
	if rec.Code != http.StatusOK || q.outboxCnt != 1 {
		t.Fatalf("valid webhook failed: status=%d outboxCnt=%d", rec.Code, q.outboxCnt)
	}

	// 3. Duplicate externalEventId -> 200 with duplicate=true and no extra outbox event
	q.duplicate = true
	req = httptest.NewRequest(http.MethodPost, "/webhooks/payment", bytes.NewReader(body))
	req.Header.Set("X-Signature", signPayload(secret, body))
	rec = httptest.NewRecorder()
	h.ReceivePayment(rec, req)
	if rec.Code != http.StatusOK || q.outboxCnt != 1 {
		t.Fatalf("duplicate webhook failed: status=%d outboxCnt=%d", rec.Code, q.outboxCnt)
	}
	var resp struct {
		Data ReceiveResult `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if !resp.Data.Duplicate {
		t.Fatal("expected duplicate=true on second delivery")
	}
}

func TestWebhookAdminListAndGet(t *testing.T) {
	evID := uuid.New()
	q := &fakeQuerier{
		events: []db.WebhookEvent{{ID: evID, Provider: "stripe", ExternalEventID: "wh_1", EventType: "payment.succeeded", Payload: []byte(`{}`), Status: "PROCESSED"}},
		byID:   map[uuid.UUID]db.WebhookEvent{evID: {ID: evID, Provider: "stripe", ExternalEventID: "wh_1", EventType: "payment.succeeded", Payload: []byte(`{}`), Status: "PROCESSED"}},
	}
	h := NewHandler(NewService(&fakeStore{q: q}, q, "sec"))

	r := chi.NewRouter()
	r.Get("/webhooks/events", h.ListEvents)
	r.Get("/webhooks/events/{id}", h.GetEvent)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhooks/events", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhooks/events/"+evID.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhooks/events/"+uuid.NewString(), nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing event status = %d, want 404", rec.Code)
	}
}

