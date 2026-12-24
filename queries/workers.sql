-- name: UpsertWorkerHeartbeat :exec
INSERT INTO worker_jobs (worker_id, worker_type, status, processed_count, failed_count, last_heartbeat_at, started_at, metadata)
VALUES ($1, $2, 'ONLINE', $3, $4, NOW(), NOW(), $5)
ON CONFLICT (worker_id) DO UPDATE
SET status = 'ONLINE',
    processed_count = EXCLUDED.processed_count,
    failed_count = EXCLUDED.failed_count,
    last_heartbeat_at = NOW(),
    metadata = EXCLUDED.metadata;

-- name: MarkWorkerOffline :exec
UPDATE worker_jobs
SET status = 'OFFLINE', last_heartbeat_at = NOW()
WHERE worker_id = $1;

-- name: InsertDeadLetterEvent :one
INSERT INTO dead_letter_events (original_event_id, event_type, queue_name, payload, failure_reason, attempt_count)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, original_event_id, event_type, queue_name, payload, failure_reason, attempt_count, replayed_at, created_at;

