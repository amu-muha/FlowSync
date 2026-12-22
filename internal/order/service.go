package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"flowsync/internal/auth"
	"flowsync/internal/database/db"
)

const (
	StatusPending    = "PENDING"
	StatusProcessing = "PROCESSING"
	StatusConfirmed  = "CONFIRMED"
	StatusFailed     = "FAILED"
	StatusCancelled  = "CANCELLED"
	StatusCompleted  = "COMPLETED"

	EventOrderCreated   = "OrderCreated"
	EventOrderCancelled = "OrderCancelled"
)

var (
	ErrNotFound           = errors.New("order not found")
	ErrForbidden          = errors.New("access denied to order")
	ErrProductNotFound    = errors.New("product not found or inactive")
	ErrOrderNotCancellable = errors.New("order cannot be cancelled in its current status")
)

// ItemInput represents a line item in a PlaceOrder request.
type ItemInput struct {
	ProductID uuid.UUID `json:"productId"`
	Quantity  int32     `json:"quantity"`
}

// PlaceOrderInput is the payload for creating a new order.
type PlaceOrderInput struct {
	Items []ItemInput `json:"items"`
}

// PlaceOrderResult is returned with 202 Accepted when an order is persisted to the outbox.
type PlaceOrderResult struct {
	OrderID uuid.UUID `json:"orderId"`
	Status  string    `json:"status"`
}

// OrderSummary represents an order row.
type OrderSummary struct {
	ID            uuid.UUID `json:"id"`
	UserID        uuid.UUID `json:"userId"`
	Status        string    `json:"status"`
	TotalAmount   int64     `json:"totalAmount"`
	FailureReason *string   `json:"failureReason,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// OrderItemDetail represents a line item inside an order.
type OrderItemDetail struct {
	ID          uuid.UUID `json:"id"`
	ProductID   uuid.UUID `json:"productId"`
	ProductName string    `json:"productName"`
	ProductSKU  string    `json:"productSku"`
	Quantity    int32     `json:"quantity"`
	UnitPrice   int64     `json:"unitPrice"`
}

// OrderDetail combines an order with its line items.
type OrderDetail struct {
	OrderSummary
	Items []OrderItemDetail `json:"items"`
}

// OrderEventRecord represents a processing history event for an order.
type OrderEventRecord struct {
	ID           uuid.UUID  `json:"id"`
	EventID      string     `json:"eventId"`
	EventType    string     `json:"eventType"`
	ConsumerName string     `json:"consumerName"`
	Status       string     `json:"status"`
	ErrorMessage *string    `json:"errorMessage,omitempty"`
	AttemptCount int32      `json:"attemptCount"`
	ProcessedAt  *time.Time `json:"processedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// OutboxEventEnvelope is the JSON structure stored in outbox_events.payload.
type OutboxEventEnvelope struct {
	EventID    string    `json:"eventId"`
	EventType  string    `json:"eventType"`
	OccurredAt time.Time `json:"occurredAt"`
	Data       any       `json:"data"`
}

// OrderCreatedData is the event data payload for OrderCreated.
type OrderCreatedData struct {
	OrderID     uuid.UUID   `json:"orderId"`
	UserID      uuid.UUID   `json:"userId"`
	TotalAmount int64       `json:"totalAmount"`
	Items       []ItemInput `json:"items"`
}

// Service handles order placement with transactional outbox writes and queries.
type Service struct {
	pool    *pgxpool.Pool
	queries db.Querier
}

// NewService creates an order Service.
func NewService(pool *pgxpool.Pool, queries db.Querier) *Service {
	return &Service{pool: pool, queries: queries}
}

// PlaceOrder atomically saves the order, order_items, and an OrderCreated outbox_event in one PostgreSQL transaction.
func (s *Service) PlaceOrder(ctx context.Context, userID uuid.UUID, in PlaceOrderInput) (*PlaceOrderResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := db.New(tx)

	type resolvedItem struct {
		productID uuid.UUID
		quantity  int32
		unitPrice int64
	}

	resolved := make([]resolvedItem, 0, len(in.Items))
	var totalAmount int64
	for _, item := range in.Items {
		prod, err := qtx.GetProductByID(ctx, item.ProductID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrProductNotFound
			}
			return nil, fmt.Errorf("lookup product %s: %w", item.ProductID, err)
		}
		if !prod.IsActive {
			return nil, ErrProductNotFound
		}
		totalAmount += prod.PriceCents * int64(item.Quantity)
		resolved = append(resolved, resolvedItem{
			productID: prod.ID,
			quantity:  item.Quantity,
			unitPrice: prod.PriceCents,
		})
	}

	ord, err := qtx.CreateOrder(ctx, db.CreateOrderParams{
		UserID:      userID,
		Status:      StatusPending,
		TotalAmount: totalAmount,
	})
	if err != nil {
		return nil, fmt.Errorf("create order: %w", err)
	}

	for _, item := range resolved {
		if _, err := qtx.CreateOrderItem(ctx, db.CreateOrderItemParams{
			OrderID:   ord.ID,
			ProductID: item.productID,
			Quantity:  item.quantity,
			UnitPrice: item.unitPrice,
		}); err != nil {
			return nil, fmt.Errorf("create order item: %w", err)
		}
	}

	payload, err := BuildOutboxPayload(EventOrderCreated, OrderCreatedData{
		OrderID:     ord.ID,
		UserID:      userID,
		TotalAmount: totalAmount,
		Items:       in.Items,
	})
	if err != nil {
		return nil, err
	}

	if _, err := qtx.CreateOutboxEvent(ctx, db.CreateOutboxEventParams{
		AggregateID: ord.ID,
		EventType:   EventOrderCreated,
		Payload:     payload,
	}); err != nil {
		return nil, fmt.Errorf("create outbox event: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return &PlaceOrderResult{
		OrderID: ord.ID,
		Status:  ord.Status,
	}, nil
}

// BuildOutboxPayload marshals an event envelope with a unique eventId.
func BuildOutboxPayload(eventType string, data any) ([]byte, error) {
	env := OutboxEventEnvelope{
		EventID:    "evt_" + uuid.NewString(),
		EventType:  eventType,
		OccurredAt: time.Now().UTC(),
		Data:       data,
	}
	b, err := json.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("marshal outbox payload: %w", err)
	}
	return b, nil
}

// ListAll returns all orders (optionally filtered by status) for ADMIN/MANAGER.
func (s *Service) ListAll(ctx context.Context, statusFilter string, limit, offset int32) ([]OrderSummary, error) {
	rows, err := s.queries.ListOrders(ctx, db.ListOrdersParams{
		Column1: statusFilter,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	return mapOrderSummaries(rows), nil
}

// ListByUser returns orders belonging to the authenticated customer.
func (s *Service) ListByUser(ctx context.Context, userID uuid.UUID, limit, offset int32) ([]OrderSummary, error) {
	rows, err := s.queries.ListOrdersByUser(ctx, db.ListOrdersByUserParams{
		UserID: userID,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list user orders: %w", err)
	}
	return mapOrderSummaries(rows), nil
}

// GetDetail returns an order and its line items, enforcing owner or ADMIN/MANAGER access.
func (s *Service) GetDetail(ctx context.Context, orderID, requesterID uuid.UUID, requesterRole string) (*OrderDetail, error) {
	ord, err := s.queries.GetOrderByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get order: %w", err)
	}

	if !canViewOrder(ord.UserID, requesterID, requesterRole) {
		return nil, ErrForbidden
	}

	items, err := s.queries.ListOrderItemsByOrderID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("list order items: %w", err)
	}

	mappedItems := make([]OrderItemDetail, 0, len(items))
	for _, it := range items {
		mappedItems = append(mappedItems, OrderItemDetail{
			ID:          it.ID,
			ProductID:   it.ProductID,
			ProductName: it.ProductName,
			ProductSKU:  it.ProductSku,
			Quantity:    it.Quantity,
			UnitPrice:   it.UnitPrice,
		})
	}

	return &OrderDetail{
		OrderSummary: mapOrderSummary(ord),
		Items:        mappedItems,
	}, nil
}

// Cancel cancels an eligible order (PENDING/PROCESSING) and records an OrderCancelled outbox event.
func (s *Service) Cancel(ctx context.Context, orderID, requesterID uuid.UUID, requesterRole string) (*OrderSummary, error) {
	ord, err := s.queries.GetOrderByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get order: %w", err)
	}

	if ord.UserID != requesterID && requesterRole != auth.RoleAdmin {
		return nil, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := db.New(tx)
	cancelled, err := qtx.CancelOrder(ctx, orderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOrderNotCancellable
		}
		return nil, fmt.Errorf("cancel order: %w", err)
	}

	payload, err := BuildOutboxPayload(EventOrderCancelled, map[string]any{
		"orderId": cancelled.ID,
		"userId":  cancelled.UserID,
	})
	if err != nil {
		return nil, err
	}
	if _, err := qtx.CreateOutboxEvent(ctx, db.CreateOutboxEventParams{
		AggregateID: cancelled.ID,
		EventType:   EventOrderCancelled,
		Payload:     payload,
	}); err != nil {
		return nil, fmt.Errorf("create cancel outbox event: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	summary := mapOrderSummary(cancelled)
	return &summary, nil
}

// GetEvents returns processing history events for an order.
func (s *Service) GetEvents(ctx context.Context, orderID, requesterID uuid.UUID, requesterRole string) ([]OrderEventRecord, error) {
	ord, err := s.queries.GetOrderByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get order: %w", err)
	}
	if !canViewOrder(ord.UserID, requesterID, requesterRole) {
		return nil, ErrForbidden
	}

	rows, err := s.queries.ListEventsByAggregateID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("list order events: %w", err)
	}

	out := make([]OrderEventRecord, 0, len(rows))
	for _, r := range rows {
		var errMsg *string
		if r.ErrorMessage.Valid {
			errMsg = &r.ErrorMessage.String
		}
		var processedAt *time.Time
		if r.ProcessedAt.Valid {
			t := r.ProcessedAt.Time
			processedAt = &t
		}
		out = append(out, OrderEventRecord{
			ID:           r.ID,
			EventID:      r.EventID,
			EventType:    r.EventType,
			ConsumerName: r.ConsumerName,
			Status:       r.Status,
			ErrorMessage: errMsg,
			AttemptCount: r.AttemptCount,
			ProcessedAt:  processedAt,
			CreatedAt:    r.CreatedAt,
		})
	}
	return out, nil
}

func canViewOrder(ownerID, requesterID uuid.UUID, requesterRole string) bool {
	return ownerID == requesterID || requesterRole == auth.RoleAdmin || requesterRole == auth.RoleManager
}

func mapOrderSummaries(rows []db.Order) []OrderSummary {
	out := make([]OrderSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapOrderSummary(r))
	}
	return out
}

func mapOrderSummary(r db.Order) OrderSummary {
	var reason *string
	if r.FailureReason.Valid {
		reason = &r.FailureReason.String
	}
	return OrderSummary{
		ID:            r.ID,
		UserID:        r.UserID,
		Status:        r.Status,
		TotalAmount:   r.TotalAmount,
		FailureReason: reason,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

