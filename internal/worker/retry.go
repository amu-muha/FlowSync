package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"

	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/rabbitmq"
)

// BrokerPublisher publishes messages to RabbitMQ exchanges.
type BrokerPublisher interface {
	Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error
}

// RetryDispatcher routes failed worker deliveries to exponential-backoff retry queues
// and moves permanently failed messages to the Dead Letter Queue + database table.
type RetryDispatcher struct {
	broker     BrokerPublisher
	queries    db.Querier
	maxRetries int
	logger     *slog.Logger
}

// NewRetryDispatcher creates a RetryDispatcher.
func NewRetryDispatcher(broker BrokerPublisher, queries db.Querier, maxRetries int, logger *slog.Logger) *RetryDispatcher {
	if maxRetries <= 0 {
		maxRetries = 5
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &RetryDispatcher{
		broker:     broker,
		queries:    queries,
		maxRetries: maxRetries,
		logger:     logger,
	}
}

// HandleFailure schedules a delayed retry if attempts remain, or routes to DLQ + dead_letter_events.
func (d *RetryDispatcher) HandleFailure(ctx context.Context, queueName string, msg amqp.Delivery, cause error) error {
	currentAttempts := rabbitmq.GetRetryCount(msg.Headers)
	nextAttempt := currentAttempts + 1

	headers := amqp.Table{}
	if msg.Headers != nil {
		maps.Copy(headers, msg.Headers)
	}
	headers[rabbitmq.HeaderRetryCount] = int32(nextAttempt)
	headers[rabbitmq.HeaderOriginalQueue] = queueName

	eventID, eventType := extractEventMetadata(msg)

	if tier, ok := rabbitmq.NextRetryTier(nextAttempt, d.maxRetries); ok {
		d.logger.Warn("scheduling delayed retry",
			"queue", queueName,
			"event_id", eventID,
			"event_type", eventType,
			"attempt", nextAttempt,
			"delay", tier.Delay,
			"retry_queue", tier.QueueName,
			"error", cause,
		)
		if err := d.broker.Publish(ctx, rabbitmq.ExchangeOrdersRetry, tier.QueueName, msg.Body, headers); err != nil {
			return fmt.Errorf("publish retry to %s: %w", tier.QueueName, err)
		}
		return nil
	}

	d.logger.Error("retries exhausted; routing to dead letter queue",
		"queue", queueName,
		"event_id", eventID,
		"event_type", eventType,
		"attempts", nextAttempt,
		"error", cause,
	)

	if err := d.broker.Publish(ctx, rabbitmq.ExchangeOrdersDLX, rabbitmq.RoutingKeyDLQ, msg.Body, headers); err != nil {
		return fmt.Errorf("publish to dlq: %w", err)
	}

	if d.queries != nil {
		payload := msg.Body
		if !json.Valid(payload) {
			payload, _ = json.Marshal(map[string]string{"raw": string(msg.Body)})
		}
		if _, err := d.queries.InsertDeadLetterEvent(ctx, db.InsertDeadLetterEventParams{
			OriginalEventID: eventID,
			EventType:       eventType,
			QueueName:       queueName,
			Payload:         payload,
			FailureReason:   cause.Error(),
			AttemptCount:    int32(nextAttempt),
		}); err != nil {
			return fmt.Errorf("persist dead letter event: %w", err)
		}
	}

	return nil
}

func extractEventMetadata(msg amqp.Delivery) (eventID, eventType string) {
	var parsed struct {
		EventID   string `json:"eventId"`
		EventType string `json:"eventType"`
	}
	if err := json.Unmarshal(msg.Body, &parsed); err == nil {
		eventID = parsed.EventID
		eventType = parsed.EventType
	}
	if eventID == "" {
		if msg.MessageId != "" {
			eventID = msg.MessageId
		} else {
			eventID = "unknown"
		}
	}
	if eventType == "" {
		if msg.RoutingKey != "" {
			eventType = msg.RoutingKey
		} else {
			eventType = "unknown"
		}
	}
	return eventID, eventType
}

