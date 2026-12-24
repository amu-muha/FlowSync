package inventory

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/order"
	"flowsync/internal/rabbitmq"
)

type fakeNotifier struct {
	published []string
}

func (f *fakeNotifier) Publish(_ context.Context, exchange, _ string, body []byte, _ amqp.Table) error {
	if exchange == rabbitmq.ExchangeNotifications {
		f.published = append(f.published, string(body))
	}
	return nil
}

type fakeQuerier struct {
	db.Querier
	duplicateEvent bool
	outOfStockID   uuid.UUID
	deductedOrder  []uuid.UUID
	orderStatus    string
	outboxTypes    []string
	notifications  int
}

func (q *fakeQuerier) InsertProcessedEventIfNotExists(_ context.Context, _ db.InsertProcessedEventIfNotExistsParams) (uuid.UUID, error) {
	if q.duplicateEvent {
		return uuid.Nil, pgx.ErrNoRows
	}
	return uuid.New(), nil
}

func (q *fakeQuerier) DeductInventory(_ context.Context, arg db.DeductInventoryParams) (db.Inventory, error) {
	if arg.ProductID == q.outOfStockID {
		return db.Inventory{}, pgx.ErrNoRows
	}
	q.deductedOrder = append(q.deductedOrder, arg.ProductID)
	return db.Inventory{ProductID: arg.ProductID, AvailableQty: 10}, nil
}

func (q *fakeQuerier) UpdateOrderStatus(_ context.Context, arg db.UpdateOrderStatusParams) (db.Order, error) {
	q.orderStatus = arg.Status
	return db.Order{ID: arg.ID, Status: arg.Status}, nil
}

func (q *fakeQuerier) CreateOutboxEvent(_ context.Context, arg db.CreateOutboxEventParams) (db.OutboxEvent, error) {
	q.outboxTypes = append(q.outboxTypes, arg.EventType)
	return db.OutboxEvent{ID: uuid.New(), EventType: arg.EventType}, nil
}

func (q *fakeQuerier) CreateNotification(_ context.Context, _ db.CreateNotificationParams) error {
	q.notifications++
	return nil
}

type fakeStore struct {
	q *fakeQuerier
}

func (s *fakeStore) WithTx(_ context.Context, fn func(qtx db.Querier) error) error {
	return fn(s.q)
}

func makeOrderCreatedDelivery(t *testing.T, oid, uid uuid.UUID, items []order.ItemInput) amqp.Delivery {
	t.Helper()
	data, _ := json.Marshal(order.OrderCreatedData{
		OrderID:     oid,
		UserID:      uid,
		TotalAmount: 1000,
		Items:       items,
	})
	env, _ := json.Marshal(eventEnvelope{
		EventID:    "evt_" + uuid.NewString(),
		EventType:  order.EventOrderCreated,
		OccurredAt: time.Now().UTC(),
		Data:       data,
	})
	return amqp.Delivery{Body: env}
}

func TestHandleOrderCreatedSuccessAndSortedLocking(t *testing.T) {
	p1 := uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000001")
	p2 := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000002")

	q := &fakeQuerier{}
	notifier := &fakeNotifier{}
	proc := NewProcessor(&fakeStore{q: q}, notifier, nil)

	msg := makeOrderCreatedDelivery(t, uuid.New(), uuid.New(), []order.ItemInput{
		{ProductID: p1, Quantity: 1},
		{ProductID: p2, Quantity: 2},
	})

	if err := proc.HandleMessage(context.Background(), msg); err != nil {
		t.Fatalf("HandleMessage failed: %v", err)
	}
	if len(q.deductedOrder) != 2 || q.deductedOrder[0] != p2 || q.deductedOrder[1] != p1 {
		t.Fatalf("expected items deducted in sorted productId order [%s, %s], got %v", p2, p1, q.deductedOrder)
	}
	if q.orderStatus != order.StatusConfirmed {
		t.Fatalf("orderStatus = %s, want CONFIRMED", q.orderStatus)
	}
	if len(q.outboxTypes) != 1 || q.outboxTypes[0] != "OrderConfirmed" {
		t.Fatalf("outboxTypes = %v, want [OrderConfirmed]", q.outboxTypes)
	}
	if q.notifications != 1 || len(notifier.published) != 1 {
		t.Fatalf("expected 1 DB notification and 1 WS broadcast, got %d and %d", q.notifications, len(notifier.published))
	}
}

func TestHandleOrderCreatedDuplicateIsIdempotent(t *testing.T) {
	q := &fakeQuerier{duplicateEvent: true}
	notifier := &fakeNotifier{}
	proc := NewProcessor(&fakeStore{q: q}, notifier, nil)

	msg := makeOrderCreatedDelivery(t, uuid.New(), uuid.New(), []order.ItemInput{
		{ProductID: uuid.New(), Quantity: 1},
	})

	if err := proc.HandleMessage(context.Background(), msg); err != nil {
		t.Fatalf("HandleMessage failed: %v", err)
	}
	if len(q.deductedOrder) != 0 || q.orderStatus != "" || len(notifier.published) != 0 {
		t.Fatal("duplicate event should not deduct inventory, update order, or publish notifications")
	}
}

func TestHandleOrderCreatedInsufficientStockMarksFailed(t *testing.T) {
	missingID := uuid.New()
	q := &fakeQuerier{outOfStockID: missingID}
	notifier := &fakeNotifier{}
	proc := NewProcessor(&fakeStore{q: q}, notifier, nil)

	msg := makeOrderCreatedDelivery(t, uuid.New(), uuid.New(), []order.ItemInput{
		{ProductID: missingID, Quantity: 5},
	})

	if err := proc.HandleMessage(context.Background(), msg); err != nil {
		t.Fatalf("HandleMessage should not return retryable error for out-of-stock: %v", err)
	}
	if q.orderStatus != order.StatusFailed {
		t.Fatalf("orderStatus = %s, want FAILED", q.orderStatus)
	}
	if len(q.outboxTypes) != 1 || q.outboxTypes[0] != "OrderFailed" {
		t.Fatalf("outboxTypes = %v, want [OrderFailed]", q.outboxTypes)
	}
	if len(notifier.published) != 1 {
		t.Fatalf("expected 1 WS broadcast for FAILED status, got %d", len(notifier.published))
	}
}
