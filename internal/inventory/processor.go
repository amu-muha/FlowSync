package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database/db"
	"flowsync/internal/order"
	"flowsync/internal/rabbitmq"
)

const ConsumerName = "inventory-worker"

var errInsufficientStock = errors.New("insufficient inventory")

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

// NotificationPublisher broadcasts real-time status events to RabbitMQ.
type NotificationPublisher interface {
	Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error
}

type eventEnvelope struct {
	EventID    string          `json:"eventId"`
	EventType  string          `json:"eventType"`
	OccurredAt time.Time       `json:"occurredAt"`
	Data       json.RawMessage `json:"data"`
}

type orderCancelledData struct {
	OrderID uuid.UUID `json:"orderId"`
	UserID  uuid.UUID `json:"userId"`
}

// Processor handles OrderCreated and OrderCancelled events idempotently.
type Processor struct {
	store  TxStore
	broker NotificationPublisher
	logger *slog.Logger
}

// NewProcessor creates an inventory Processor.
func NewProcessor(store TxStore, broker NotificationPublisher, logger *slog.Logger) *Processor {
	if logger == nil {
		logger = slog.Default()
	}
	return &Processor{store: store, broker: broker, logger: logger}
}

// HandleMessage routes incoming RabbitMQ deliveries by eventType.
func (p *Processor) HandleMessage(ctx context.Context, msg amqp.Delivery) error {
	var env eventEnvelope
	if err := json.Unmarshal(msg.Body, &env); err != nil {
		return fmt.Errorf("unmarshal event envelope: %w", err)
	}
	if env.EventID == "" {
		return errors.New("missing eventId in envelope")
	}

	switch env.EventType {
	case order.EventOrderCreated:
		return p.handleOrderCreated(ctx, env, msg.Body)
	case order.EventOrderCancelled:
		return p.handleOrderCancelled(ctx, env, msg.Body)
	default:
		p.logger.Warn("ignoring unknown event type", "event_type", env.EventType, "event_id", env.EventID)
		return nil
	}
}

func (p *Processor) handleOrderCreated(ctx context.Context, env eventEnvelope, rawPayload []byte) error {
	var data order.OrderCreatedData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return fmt.Errorf("unmarshal OrderCreated data: %w", err)
	}

	// Sort items by ProductID to acquire row locks in a consistent order and avoid deadlocks.
	sortedItems := make([]order.ItemInput, len(data.Items))
	copy(sortedItems, data.Items)
	sort.Slice(sortedItems, func(i, j int) bool {
		return sortedItems[i].ProductID.String() < sortedItems[j].ProductID.String()
	})

	duplicate := false
	err := p.store.WithTx(ctx, func(qtx db.Querier) error {
		_, err := qtx.InsertProcessedEventIfNotExists(ctx, db.InsertProcessedEventIfNotExistsParams{
			EventID:      env.EventID,
			EventType:    env.EventType,
			AggregateID:  data.OrderID,
			ConsumerName: ConsumerName,
			Payload:      rawPayload,
			Status:       "PROCESSED",
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				duplicate = true
				return nil
			}
			return fmt.Errorf("insert processed event: %w", err)
		}

		for _, item := range sortedItems {
			if _, err := qtx.DeductInventory(ctx, db.DeductInventoryParams{
				ProductID:    item.ProductID,
				AvailableQty: item.Quantity,
			}); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("%w: product %s", errInsufficientStock, item.ProductID)
				}
				return fmt.Errorf("deduct inventory for %s: %w", item.ProductID, err)
			}
		}

		if _, err := qtx.UpdateOrderStatus(ctx, db.UpdateOrderStatusParams{
			ID:     data.OrderID,
			Status: order.StatusConfirmed,
		}); err != nil {
			return fmt.Errorf("update order confirmed: %w", err)
		}

		outboxPayload, err := order.BuildOutboxPayload("OrderConfirmed", map[string]any{
			"orderId":     data.OrderID,
			"userId":      data.UserID,
			"totalAmount": data.TotalAmount,
		})
		if err != nil {
			return err
		}
		if _, err := qtx.CreateOutboxEvent(ctx, db.CreateOutboxEventParams{
			AggregateID: data.OrderID,
			EventType:   "OrderConfirmed",
			Payload:     outboxPayload,
		}); err != nil {
			return fmt.Errorf("create OrderConfirmed outbox: %w", err)
		}

		meta, _ := json.Marshal(map[string]any{"orderId": data.OrderID, "status": order.StatusConfirmed})
		if err := qtx.CreateNotification(ctx, db.CreateNotificationParams{
			UserID:   data.UserID,
			EventID:  env.EventID,
			Title:    "Order Confirmed",
			Message:  fmt.Sprintf("Order %s has been confirmed and inventory reserved.", data.OrderID),
			Type:     "order.status.updated",
			Metadata: meta,
		}); err != nil {
			return fmt.Errorf("create confirmed notification: %w", err)
		}

		return nil
	})

	if duplicate {
		p.logger.Info("skipping duplicate OrderCreated event", "event_id", env.EventID, "order_id", data.OrderID)
		return nil
	}

	if errors.Is(err, errInsufficientStock) {
		if failErr := p.markOrderFailed(ctx, env, data, rawPayload, err.Error()); failErr != nil {
			return failErr
		}
		p.publishStatusUpdate(ctx, data.OrderID, data.UserID, order.StatusFailed)
		return nil
	}

	if err != nil {
		return err
	}

	p.publishStatusUpdate(ctx, data.OrderID, data.UserID, order.StatusConfirmed)
	return nil
}

func (p *Processor) markOrderFailed(ctx context.Context, env eventEnvelope, data order.OrderCreatedData, rawPayload []byte, reason string) error {
	return p.store.WithTx(ctx, func(qtx db.Querier) error {
		if _, err := qtx.InsertProcessedEventIfNotExists(ctx, db.InsertProcessedEventIfNotExistsParams{
			EventID:      env.EventID,
			EventType:    env.EventType,
			AggregateID:  data.OrderID,
			ConsumerName: ConsumerName,
			Payload:      rawPayload,
			Status:       "PROCESSED",
		}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("record failed-order event: %w", err)
		}

		if _, err := qtx.UpdateOrderStatus(ctx, db.UpdateOrderStatusParams{
			ID:            data.OrderID,
			Status:        order.StatusFailed,
			FailureReason: pgtype.Text{String: reason, Valid: true},
		}); err != nil {
			return fmt.Errorf("update order failed: %w", err)
		}

		outboxPayload, err := order.BuildOutboxPayload("OrderFailed", map[string]any{
			"orderId": data.OrderID,
			"userId":  data.UserID,
			"reason":  reason,
		})
		if err != nil {
			return err
		}
		if _, err := qtx.CreateOutboxEvent(ctx, db.CreateOutboxEventParams{
			AggregateID: data.OrderID,
			EventType:   "OrderFailed",
			Payload:     outboxPayload,
		}); err != nil {
			return fmt.Errorf("create OrderFailed outbox: %w", err)
		}

		meta, _ := json.Marshal(map[string]any{"orderId": data.OrderID, "status": order.StatusFailed, "reason": reason})
		if err := qtx.CreateNotification(ctx, db.CreateNotificationParams{
			UserID:   data.UserID,
			EventID:  env.EventID,
			Title:    "Order Failed",
			Message:  fmt.Sprintf("Order %s could not be fulfilled: %s", data.OrderID, reason),
			Type:     "order.status.updated",
			Metadata: meta,
		}); err != nil {
			return fmt.Errorf("create failed notification: %w", err)
		}
		return nil
	})
}

func (p *Processor) handleOrderCancelled(ctx context.Context, env eventEnvelope, rawPayload []byte) error {
	var data orderCancelledData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return fmt.Errorf("unmarshal OrderCancelled data: %w", err)
	}

	duplicate := false
	err := p.store.WithTx(ctx, func(qtx db.Querier) error {
		_, err := qtx.InsertProcessedEventIfNotExists(ctx, db.InsertProcessedEventIfNotExistsParams{
			EventID:      env.EventID,
			EventType:    env.EventType,
			AggregateID:  data.OrderID,
			ConsumerName: ConsumerName,
			Payload:      rawPayload,
			Status:       "PROCESSED",
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				duplicate = true
				return nil
			}
			return fmt.Errorf("insert processed event: %w", err)
		}

		items, err := qtx.ListOrderItemsByOrderID(ctx, data.OrderID)
		if err != nil {
			return fmt.Errorf("list order items: %w", err)
		}
		sort.Slice(items, func(i, j int) bool {
			return items[i].ProductID.String() < items[j].ProductID.String()
		})
		for _, it := range items {
			if err := qtx.RestoreInventory(ctx, db.RestoreInventoryParams{
				ProductID:    it.ProductID,
				AvailableQty: it.Quantity,
			}); err != nil {
				return fmt.Errorf("restore inventory for %s: %w", it.ProductID, err)
			}
		}

		meta, _ := json.Marshal(map[string]any{"orderId": data.OrderID, "status": order.StatusCancelled})
		if err := qtx.CreateNotification(ctx, db.CreateNotificationParams{
			UserID:   data.UserID,
			EventID:  env.EventID,
			Title:    "Order Cancelled",
			Message:  fmt.Sprintf("Order %s has been cancelled.", data.OrderID),
			Type:     "order.status.updated",
			Metadata: meta,
		}); err != nil {
			return fmt.Errorf("create cancelled notification: %w", err)
		}
		return nil
	})
	if duplicate || err != nil {
		return err
	}

	p.publishStatusUpdate(ctx, data.OrderID, data.UserID, order.StatusCancelled)
	return nil
}

func (p *Processor) publishStatusUpdate(ctx context.Context, orderID, userID uuid.UUID, status string) {
	if p.broker == nil {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"eventId": "ws_" + uuid.NewString(),
		"event":   "order.status.updated",
		"userId":  userID,
		"data": map[string]any{
			"orderId":   orderID,
			"status":    status,
			"timestamp": time.Now().UTC(),
		},
	})
	if err != nil {
		return
	}
	if err := p.broker.Publish(ctx, rabbitmq.ExchangeNotifications, "", payload, nil); err != nil {
		p.logger.Warn("failed to publish ws notification", "order_id", orderID, "status", status, "error", err)
	}
}
