-- name: InsertProcessedEventIfNotExists :one
INSERT INTO events (event_id, event_type, aggregate_id, consumer_name, payload, status, processed_at)
VALUES ($1, $2, $3, $4, $5, $6, NOW())
ON CONFLICT (event_id, consumer_name) DO NOTHING
RETURNING id;

-- name: UpdateEventStatus :exec
UPDATE events
SET status = $3, error_message = $4, processed_at = NOW()
WHERE event_id = $1 AND consumer_name = $2;

-- name: DeductInventory :one
UPDATE inventory
SET available_qty = available_qty - $2, updated_at = NOW()
WHERE product_id = $1 AND available_qty >= $2
RETURNING product_id, available_qty, reserved_qty, updated_at;

-- name: RestoreInventory :exec
UPDATE inventory
SET available_qty = available_qty + $2, updated_at = NOW()
WHERE product_id = $1;

-- name: UpdateOrderStatus :one
UPDATE orders
SET status = $2, failure_reason = $3, updated_at = NOW()
WHERE id = $1
RETURNING id, user_id, status, total_amount, failure_reason, created_at, updated_at;

-- name: CreateNotification :exec
INSERT INTO notifications (user_id, event_id, title, message, type, metadata)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, event_id) DO NOTHING;
