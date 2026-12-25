package notification

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
)

type sentEmail struct {
	to      string
	subject string
	body    string
}

type fakeSender struct {
	sent []sentEmail
}

func (f *fakeSender) Send(_ context.Context, to, subject, body string) error {
	f.sent = append(f.sent, sentEmail{to: to, subject: subject, body: body})
	return nil
}

type fakeQuerier struct {
	db.Querier
	duplicate bool
	user      db.User
}

func (q *fakeQuerier) InsertProcessedEventIfNotExists(_ context.Context, _ db.InsertProcessedEventIfNotExistsParams) (uuid.UUID, error) {
	if q.duplicate {
		return uuid.Nil, pgx.ErrNoRows
	}
	return uuid.New(), nil
}

func (q *fakeQuerier) GetUserByID(_ context.Context, _ uuid.UUID) (db.User, error) {
	return q.user, nil
}

type fakeStore struct {
	q *fakeQuerier
}

func (s *fakeStore) WithTx(_ context.Context, fn func(qtx db.Querier) error) error {
	return fn(s.q)
}

func makeEmailDelivery(t *testing.T, eventType string, data orderEmailData) amqp.Delivery {
	t.Helper()
	rawData, _ := json.Marshal(data)
	env, _ := json.Marshal(eventEnvelope{
		EventID:    "evt_" + uuid.NewString(),
		EventType:  eventType,
		OccurredAt: time.Now().UTC(),
		Data:       rawData,
	})
	return amqp.Delivery{Body: env}
}

func TestEmailProcessorOrderConfirmedAndFailed(t *testing.T) {
	uid := uuid.New()
	oid := uuid.New()
	q := &fakeQuerier{
		user: db.User{ID: uid, Email: "alice@example.com", FullName: "Alice"},
	}
	sender := &fakeSender{}
	proc := NewEmailProcessor(&fakeStore{q: q}, sender, nil)

	if err := proc.HandleMessage(context.Background(), makeEmailDelivery(t, "OrderConfirmed", orderEmailData{
		OrderID: oid, UserID: uid, TotalAmount: 4200,
	})); err != nil {
		t.Fatalf("OrderConfirmed failed: %v", err)
	}
	if len(sender.sent) != 1 || sender.sent[0].to != "alice@example.com" || !strings.Contains(sender.sent[0].subject, "Confirmed") {
		t.Fatalf("unexpected sent emails: %+v", sender.sent)
	}

	if err := proc.HandleMessage(context.Background(), makeEmailDelivery(t, "OrderFailed", orderEmailData{
		OrderID: oid, UserID: uid, Reason: "insufficient inventory",
	})); err != nil {
		t.Fatalf("OrderFailed failed: %v", err)
	}
	if len(sender.sent) != 2 || !strings.Contains(sender.sent[1].body, "insufficient inventory") {
		t.Fatalf("unexpected OrderFailed email: %+v", sender.sent)
	}
}

func TestEmailProcessorDuplicateIsIdempotent(t *testing.T) {
	q := &fakeQuerier{duplicate: true}
	sender := &fakeSender{}
	proc := NewEmailProcessor(&fakeStore{q: q}, sender, nil)

	err := proc.HandleMessage(context.Background(), makeEmailDelivery(t, "OrderConfirmed", orderEmailData{
		OrderID: uuid.New(), UserID: uuid.New(),
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sender.sent) != 0 {
		t.Fatalf("expected 0 emails for duplicate event, got %d", len(sender.sent))
	}
}

func TestEmailProcessorSimulatedFailureTriggersRetry(t *testing.T) {
	uid := uuid.New()
	q := &fakeQuerier{
		user: db.User{ID: uid, Email: "alice@example.com", FullName: "Alice"},
	}
	proc := NewEmailProcessor(&fakeStore{q: q}, &SimulatedSender{SimulateFailure: true}, nil)

	err := proc.HandleMessage(context.Background(), makeEmailDelivery(t, "OrderConfirmed", orderEmailData{
		OrderID: uuid.New(), UserID: uid,
	}))
	if err == nil {
		t.Fatal("expected error when SimulateFailure=true")
	}
}
