-- name: InsertWebhookEvent :one
INSERT INTO webhook_events (provider, external_event_id, event_type, payload, signature_valid, status)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (provider, external_event_id) DO NOTHING
RETURNING id, provider, external_event_id, event_type, payload, signature_valid, status, received_at, processed_at;

-- name: MarkWebhookEventStatus :exec
UPDATE webhook_events
SET status = $2, processed_at = NOW()
WHERE id = $1;

-- name: ListWebhookEvents :many
SELECT id, provider, external_event_id, event_type, payload, signature_valid, status, received_at, processed_at
FROM webhook_events
ORDER BY received_at DESC
LIMIT $1 OFFSET $2;

-- name: GetWebhookEventByID :one
SELECT id, provider, external_event_id, event_type, payload, signature_valid, status, received_at, processed_at
FROM webhook_events
WHERE id = $1;

