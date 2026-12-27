package tests

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/database"
	"flowsync/internal/database/db"
	"flowsync/internal/inventory"
	"flowsync/internal/order"
	"flowsync/internal/outbox"
	"flowsync/internal/product"
	"flowsync/internal/rabbitmq"
	"flowsync/internal/worker"
)

// Run with: INTEGRATION_TEST=true DATABASE_URL=... RABBITMQ_URL=... go test -v ./tests/...
func requireIntegrationEnv(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("INTEGRATION_TEST") != "true" {
		t.Skip("set INTEGRATION_TEST=true with running Postgres & RabbitMQ to execute integration tests")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://flowsync:flowsync@localhost:5432/flowsync?sslmode=disable"
	}
	mqURL := os.Getenv("RABBITMQ_URL")
	if mqURL == "" {
		mqURL = "amqp://flowsync:flowsync@localhost:5672/"
	}
	return dbURL, mqURL
}

func setupPool(t *testing.T, dbURL string) *pgxpool.Pool {
	t.Helper()
	pool, err := database.NewPool(context.Background(), dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestIntegrationOrderOutboxInventoryAndConcurrency(t *testing.T) {
	dbURL, mqURL := requireIntegrationEnv(t)
	ctx := context.Background()
	pool := setupPool(t, dbURL)
	q := db.New(pool)

	// 1. Seed a customer and a product with limited stock (5 units).
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        "int-" + uuid.NewString() + "@example.com",
		PasswordHash: "hashed",
		FullName:     "Integration Tester",
		Role:         "CUSTOMER",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	prodSvc := product.NewService(pool, q)
	prod, err := prodSvc.Create(ctx, product.CreateInput{
		SKU:          "INT-" + uuid.NewString()[:8],
		Name:         "Concurrent Widget",
		PriceCents:   1500,
		InitialStock: 5,
	})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}

	orderSvc := order.NewService(pool, q)

	// 2. Place a valid order for 2 units -> 202 / PENDING + outbox row created.
	res, err := orderSvc.PlaceOrder(ctx, user.ID, order.PlaceOrderInput{
		Items: []order.ItemInput{{ProductID: prod.ID, Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("place order: %v", err)
	}
	if res.Status != order.StatusPending {
		t.Fatalf("initial status = %s, want PENDING", res.Status)
	}

	// 3. Connect RabbitMQ, publish outbox batch, and process via Inventory Processor.
	mq, err := rabbitmq.Connect(mqURL)
	if err != nil {
		t.Fatalf("connect rabbitmq: %v", err)
	}
	defer func() { _ = mq.Close() }()

	pub := outbox.NewPublisher(outbox.NewPGXStore(pool), mq, 100*time.Millisecond, 50, nil)
	if count, err := pub.ProcessBatch(ctx); err != nil || count == 0 {
		t.Fatalf("outbox ProcessBatch count=%d err=%v", count, err)
	}

	// 4. Simulate Inventory Processor handling + duplicate redelivery (idempotency).
	proc := inventory.NewProcessor(inventory.NewPGXStore(pool), mq, nil)
	payload, _ := order.BuildOutboxPayload(order.EventOrderCreated, order.OrderCreatedData{
		OrderID:     res.OrderID,
		UserID:      user.ID,
		TotalAmount: 3000,
		Items:       []order.ItemInput{{ProductID: prod.ID, Quantity: 2}},
	})
	delivery := amqp.Delivery{Body: payload}
	if err := proc.HandleMessage(ctx, delivery); err != nil {
		t.Fatalf("first HandleMessage failed: %v", err)
	}
	// Duplicate delivery of exact same eventId must be a no-op.
	if err := proc.HandleMessage(ctx, delivery); err != nil {
		t.Fatalf("duplicate HandleMessage failed: %v", err)
	}

	updatedProd, err := prodSvc.Get(ctx, prod.ID)
	if err != nil {
		t.Fatalf("get product: %v", err)
	}
	if updatedProd.AvailableQty != 3 {
		t.Fatalf("stock after idempotent processing = %d, want 3", updatedProd.AvailableQty)
	}

	// 5. Concurrent orders for remaining 3 units (5 concurrent requests of 1 unit each).
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ordRes, err := orderSvc.PlaceOrder(ctx, user.ID, order.PlaceOrderInput{
				Items: []order.ItemInput{{ProductID: prod.ID, Quantity: 1}},
			})
			if err != nil {
				return
			}
			p, _ := order.BuildOutboxPayload(order.EventOrderCreated, order.OrderCreatedData{
				OrderID:     ordRes.OrderID,
				UserID:      user.ID,
				TotalAmount: 1500,
				Items:       []order.ItemInput{{ProductID: prod.ID, Quantity: 1}},
			})
			_ = proc.HandleMessage(ctx, amqp.Delivery{Body: p})
		}()
	}
	wg.Wait()

	finalProd, err := prodSvc.Get(ctx, prod.ID)
	if err != nil {
		t.Fatalf("get final product: %v", err)
	}
	if finalProd.AvailableQty != 0 {
		t.Fatalf("final stock = %d, want 0 (no overselling or leftover)", finalProd.AvailableQty)
	}
}

func TestIntegrationOutboxRemainsPendingWhenRabbitMQDown(t *testing.T) {
	dbURL, _ := requireIntegrationEnv(t)
	ctx := context.Background()
	pool := setupPool(t, dbURL)
	q := db.New(pool)

	// Simulate RabbitMQ unavailable during outbox publish.
	failingBroker := &failingPublisher{}
	aggID := uuid.New()
	raw, _ := json.Marshal(map[string]any{"eventId": "evt_" + uuid.NewString()})
	ev, err := q.CreateOutboxEvent(ctx, db.CreateOutboxEventParams{
		AggregateID: aggID,
		EventType:   "OrderCreated",
		Payload:     raw,
	})
	if err != nil {
		t.Fatalf("create outbox event: %v", err)
	}

	pub := outbox.NewPublisher(outbox.NewPGXStore(pool), failingBroker, 100*time.Millisecond, 10, nil)
	count, err := pub.ProcessBatch(ctx)
	if err != nil {
		t.Fatalf("ProcessBatch error: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 published when broker is down, got %d", count)
	}

	var publishedAtIsNull bool
	if err := pool.QueryRow(ctx, "SELECT published_at IS NULL FROM outbox_events WHERE id = $1", ev.ID).Scan(&publishedAtIsNull); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if !publishedAtIsNull {
		t.Fatal("outbox event should remain unpublished when RabbitMQ is unavailable")
	}
}

type failingPublisher struct{}

func (f *failingPublisher) Publish(_ context.Context, _, _ string, _ []byte, _ amqp.Table) error {
	return amqp.ErrClosed
}

// Keep unused import check happy if worker package is referenced in future expansions.
var _ = worker.Config{}
