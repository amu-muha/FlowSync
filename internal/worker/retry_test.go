package worker

import (
	"context"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/rabbitmq"
)

type publishedMsg struct {
	exchange   string
	routingKey string
	headers    amqp.Table
}

type mockBroker struct {
	msgs []publishedMsg
}

func (m *mockBroker) Publish(_ context.Context, exchange, routingKey string, _ []byte, headers amqp.Table) error {
	m.msgs = append(m.msgs, publishedMsg{exchange: exchange, routingKey: routingKey, headers: headers})
	return nil
}

type mockDLQQueries struct {
	db.Querier
	inserted []db.InsertDeadLetterEventParams
}

func (m *mockDLQQueries) InsertDeadLetterEvent(_ context.Context, arg db.InsertDeadLetterEventParams) (db.DeadLetterEvent, error) {
	m.inserted = append(m.inserted, arg)
	return db.DeadLetterEvent{}, nil
}

func TestHandleFailureSchedulesRetriesThenDLQ(t *testing.T) {
	broker := &mockBroker{}
	queries := &mockDLQQueries{}
	d := NewRetryDispatcher(broker, queries, 5, nil)

	body := []byte(`{"eventId":"evt_abc","eventType":"OrderCreated"}`)

	// Attempts 1..5 should route to retry.1s..retry.16s and never insert into DLQ.
	wantQueues := []string{"retry.1s", "retry.2s", "retry.4s", "retry.8s", "retry.16s"}
	for i, wantQueue := range wantQueues {
		msg := amqp.Delivery{
			Body:    body,
			Headers: amqp.Table{rabbitmq.HeaderRetryCount: int32(i)},
		}
		if err := d.HandleFailure(context.Background(), rabbitmq.QueueInventory, msg, errors.New("db timeout")); err != nil {
			t.Fatalf("attempt %d failed: %v", i+1, err)
		}
		last := broker.msgs[len(broker.msgs)-1]
		if last.exchange != rabbitmq.ExchangeOrdersRetry || last.routingKey != wantQueue {
			t.Fatalf("attempt %d routed to %s/%s, want %s/%s", i+1, last.exchange, last.routingKey, rabbitmq.ExchangeOrdersRetry, wantQueue)
		}
		if got := rabbitmq.GetRetryCount(last.headers); got != i+1 {
			t.Fatalf("attempt %d x-retry-count = %d, want %d", i+1, got, i+1)
		}
	}

	if len(queries.inserted) != 0 {
		t.Fatalf("expected 0 DLQ inserts during retries, got %d", len(queries.inserted))
	}

	// Attempt 6 exceeds maxRetries=5 and must route to DLQ + persist dead_letter_events.
	msg := amqp.Delivery{
		Body:    body,
		Headers: amqp.Table{rabbitmq.HeaderRetryCount: int32(5)},
	}
	if err := d.HandleFailure(context.Background(), rabbitmq.QueueInventory, msg, errors.New("permanent failure")); err != nil {
		t.Fatalf("dlq dispatch failed: %v", err)
	}

	last := broker.msgs[len(broker.msgs)-1]
	if last.exchange != rabbitmq.ExchangeOrdersDLX || last.routingKey != rabbitmq.RoutingKeyDLQ {
		t.Fatalf("expected DLQ publish, got %s/%s", last.exchange, last.routingKey)
	}
	if len(queries.inserted) != 1 {
		t.Fatalf("expected 1 DLQ DB insert, got %d", len(queries.inserted))
	}
	rec := queries.inserted[0]
	if rec.OriginalEventID != "evt_abc" || rec.EventType != "OrderCreated" || rec.QueueName != rabbitmq.QueueInventory || rec.AttemptCount != 6 {
		t.Fatalf("unexpected DLQ record: %+v", rec)
	}
}

