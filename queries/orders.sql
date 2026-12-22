-- name: CreateOrder :one
INSERT INTO orders (user_id, status, total_amount)
VALUES ($1, $2, $3)
RETURNING id, user_id, status, total_amount, failure_reason, created_at, updated_at;

-- name: CreateOrderItem :one
INSERT INTO order_items (order_id, product_id, quantity, unit_price)
VALUES ($1, $2, $3, $4)
RETURNING id, order_id, product_id, quantity, unit_price, created_at;

-- name: CreateOutboxEvent :one
INSERT INTO outbox_events (aggregate_id, event_type, payload)
VALUES ($1, $2, $3)
RETURNING id, aggregate_id, event_type, payload, created_at, published_at, attempts, last_error;

-- name: GetOrderByID :one
SELECT id, user_id, status, total_amount, failure_reason, created_at, updated_at
FROM orders
WHERE id = $1;

-- name: ListOrderItemsByOrderID :many
SELECT oi.id, oi.order_id, oi.product_id, oi.quantity, oi.unit_price, oi.created_at, p.name AS product_name, p.sku AS product_sku
FROM order_items oi
JOIN products p ON p.id = oi.product_id
WHERE oi.order_id = $1
ORDER BY oi.created_at ASC;

-- name: ListOrders :many
SELECT id, user_id, status, total_amount, failure_reason, created_at, updated_at
FROM orders
WHERE ($1::text = '' OR status = $1)
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: ListOrdersByUser :many
SELECT id, user_id, status, total_amount, failure_reason, created_at, updated_at
FROM orders
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: CancelOrder :one
UPDATE orders
SET status = 'CANCELLED', updated_at = NOW()
WHERE id = $1 AND status IN ('PENDING', 'PROCESSING')
RETURNING id, user_id, status, total_amount, failure_reason, created_at, updated_at;

-- name: ListEventsByAggregateID :many
SELECT id, event_id, event_type, aggregate_id, consumer_name, payload, status, error_message, attempt_count, processed_at, created_at
FROM events
WHERE aggregate_id = $1
ORDER BY created_at ASC;

