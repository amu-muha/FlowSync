package outbox

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/rabbitmq"
)

type fakeBroker struct {
	failEventType string
	published     []string
}

func (f *fakeBroker) Publish(_ context.Context, exchange, routingKey string, _ []byte, _ amqp.Table) error {
	if exchange != rabbitmq.ExchangeOrders {
		return errors.New("unexpected exchange")
	}
	if routingKey == f.failEventType {
		return errors.New("rabbitmq unavailable")
	}
	f.published = append(f.published, routingKey)
	return nil
}

type fakeQuerier struct {
	db.Querier
	publishedIDs []uuid.UUID
	failed       map[uuid.UUID]string
}

func (q *fakeQuerier) MarkOutboxEventPublished(_ context.Context, id uuid.UUID) error {
	q.publishedIDs = append(q.publishedIDs, id)
	return nil
}

func (q *fakeQuerier) MarkOutboxEventFailed(_ context.Context, arg db.MarkOutboxEventFailedParams) error {
	if q.failed == nil {
		q.failed = make(map[uuid.UUID]string)
	}
	q.failed[arg.ID] = arg.LastError.String
	return nil
}

type fakeStore struct {
	events  []db.OutboxEvent
	querier *fakeQuerier
}

func (s *fakeStore) WithOutboxBatch(_ context.Context, _ int32, fn func(qtx db.Querier, events []db.OutboxEvent) error) error {
	return fn(s.querier, s.events)
}

func TestProcessBatchSuccessAndFailure(t *testing.T) {
	okID := uuid.New()
	failID := uuid.New()

	store := &fakeStore{
		events: []db.OutboxEvent{
			{ID: okID, AggregateID: uuid.New(), EventType: "OrderCreated", Payload: []byte(`{"eventId":"evt_1"}`)},
			{ID: failID, AggregateID: uuid.New(), EventType: "OrderCancelled", Payload: []byte(`{"eventId":"evt_2"}`)},
		},
		querier: &fakeQuerier{},
	}
	broker := &fakeBroker{failEventType: "OrderCancelled"}

	pub := NewPublisher(store, broker, 100*time.Millisecond, 50, nil)
	count, err := pub.ProcessBatch(context.Background())
	if err != nil {
		t.Fatalf("ProcessBatch returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("published count = %d, want 1", count)
	}
	if len(store.querier.publishedIDs) != 1 || store.querier.publishedIDs[0] != okID {
		t.Fatalf("expected %s to be marked published, got %v", okID, store.querier.publishedIDs)
	}
	if store.querier.failed[failID] != "rabbitmq unavailable" {
		t.Fatalf("expected %s failure reason recorded, got %q", failID, store.querier.failed[failID])
	}
}

