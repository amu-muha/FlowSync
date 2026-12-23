package rabbitmq

import (
	"fmt"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	ExchangeOrders        = "orders.exchange"
	ExchangeOrdersRetry   = "orders.retry.exchange"
	ExchangeOrdersDLX     = "orders.dlx"
	ExchangeNotifications = "notifications.fanout"

	QueueInventory = "inventory.queue"
	QueueEmail     = "email.queue"
	QueueDLQ       = "orders.dlq"

	RoutingKeyDLQ = "dlq"

	HeaderRetryCount    = "x-retry-count"
	HeaderOriginalQueue = "x-original-queue"
)

// RetryTier defines a delayed retry queue and its TTL.
type RetryTier struct {
	QueueName string
	Delay     time.Duration
}

// RetryTiers defines the exponential backoff schedule: 1s, 2s, 4s, 8s, 16s.
var RetryTiers = []RetryTier{
	{QueueName: "retry.1s", Delay: 1 * time.Second},
	{QueueName: "retry.2s", Delay: 2 * time.Second},
	{QueueName: "retry.4s", Delay: 4 * time.Second},
	{QueueName: "retry.8s", Delay: 8 * time.Second},
	{QueueName: "retry.16s", Delay: 16 * time.Second},
}

// DeclareTopology idempotently declares all durable exchanges, queues, retry queues, and bindings.
func DeclareTopology(ch *amqp.Channel) error {
	exchanges := []struct {
		name string
		kind string
	}{
		{ExchangeOrders, "topic"},
		{ExchangeOrdersRetry, "direct"},
		{ExchangeOrdersDLX, "direct"},
		{ExchangeNotifications, "fanout"},
	}
	for _, ex := range exchanges {
		if err := ch.ExchangeDeclare(ex.name, ex.kind, true, false, false, false, nil); err != nil {
			return fmt.Errorf("declare exchange %s: %w", ex.name, err)
		}
	}

	// Dead Letter Queue
	if _, err := ch.QueueDeclare(QueueDLQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq %s: %w", QueueDLQ, err)
	}
	if err := ch.QueueBind(QueueDLQ, RoutingKeyDLQ, ExchangeOrdersDLX, false, nil); err != nil {
		return fmt.Errorf("bind dlq %s: %w", QueueDLQ, err)
	}

	// Primary worker queues
	if _, err := ch.QueueDeclare(QueueInventory, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare queue %s: %w", QueueInventory, err)
	}
	for _, rk := range []string{"OrderCreated", "OrderCancelled"} {
		if err := ch.QueueBind(QueueInventory, rk, ExchangeOrders, false, nil); err != nil {
			return fmt.Errorf("bind %s to %s: %w", QueueInventory, rk, err)
		}
	}

	if _, err := ch.QueueDeclare(QueueEmail, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare queue %s: %w", QueueEmail, err)
	}
	for _, rk := range []string{"OrderConfirmed", "OrderFailed"} {
		if err := ch.QueueBind(QueueEmail, rk, ExchangeOrders, false, nil); err != nil {
			return fmt.Errorf("bind %s to %s: %w", QueueEmail, rk, err)
		}
	}

	// Exponential-backoff retry queues: when TTL expires, RabbitMQ dead-letters
	// the message back to ExchangeOrders preserving its original routing key.
	for _, tier := range RetryTiers {
		args := amqp.Table{
			"x-message-ttl":          int32(tier.Delay.Milliseconds()),
			"x-dead-letter-exchange": ExchangeOrders,
		}
		if _, err := ch.QueueDeclare(tier.QueueName, true, false, false, false, args); err != nil {
			return fmt.Errorf("declare retry queue %s: %w", tier.QueueName, err)
		}
		if err := ch.QueueBind(tier.QueueName, tier.QueueName, ExchangeOrdersRetry, false, nil); err != nil {
			return fmt.Errorf("bind retry queue %s: %w", tier.QueueName, err)
		}
	}

	return nil
}

// GetRetryCount extracts the retry attempt count from AMQP headers.
func GetRetryCount(headers amqp.Table) int {
	if headers == nil {
		return 0
	}
	val, ok := headers[HeaderRetryCount]
	if !ok {
		return 0
	}
	switch v := val.(type) {
	case int:
		return v
	case int32:
		return int(v)
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	default:
		return 0
	}
}

// NextRetryTier returns the retry queue for the given 1-based attempt number,
// or ok=false when attempts exceed maxRetries (or the configured RetryTiers).
func NextRetryTier(attempt int, maxRetries int) (RetryTier, bool) {
	if attempt < 1 || attempt > maxRetries || attempt > len(RetryTiers) {
		return RetryTier{}, false
	}
	return RetryTiers[attempt-1], true
}
