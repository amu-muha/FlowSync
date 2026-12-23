-- name: FetchUnpublishedOutboxEvents :many
SELECT id, aggregate_id, event_type, payload, created_at, published_at, attempts, last_error
FROM outbox_events
WHERE published_at IS NULL
ORDER BY created_at ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventPublished :exec
UPDATE outbox_events
SET published_at = NOW(), attempts = attempts + 1, last_error = NULL
WHERE id = $1;

-- name: MarkOutboxEventFailed :exec
UPDATE outbox_events
SET attempts = attempts + 1, last_error = $2
WHERE id = $1;

