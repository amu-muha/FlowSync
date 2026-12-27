-- name: ListEvents :many
SELECT id, event_id, event_type, aggregate_id, consumer_name, payload, status, error_message, attempt_count, processed_at, created_at
FROM events
WHERE ($1::text = '' OR status = $1)
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetEventByID :one
SELECT id, event_id, event_type, aggregate_id, consumer_name, payload, status, error_message, attempt_count, processed_at, created_at
FROM events
WHERE id = $1;

-- name: MarkEventForRetry :one
UPDATE events
SET status = 'PENDING', attempt_count = attempt_count + 1, error_message = NULL
WHERE id = $1 AND status = 'FAILED'
RETURNING id, event_id, event_type, aggregate_id, consumer_name, payload, status, error_message, attempt_count, processed_at, created_at;

-- name: GetEventStatistics :one
SELECT
    COUNT(*)::bigint AS total,
    COUNT(*) FILTER (WHERE status = 'PROCESSED')::bigint AS processed,
    COUNT(*) FILTER (WHERE status = 'FAILED')::bigint AS failed,
    COUNT(*) FILTER (WHERE status = 'PENDING')::bigint AS pending,
    COUNT(*) FILTER (WHERE status = 'PROCESSING')::bigint AS processing
FROM events;

-- name: ListWorkers :many
SELECT id, worker_id, worker_type, status, processed_count, failed_count, last_heartbeat_at, started_at, metadata
FROM worker_jobs
ORDER BY last_heartbeat_at DESC;

-- name: GetWorkerByID :one
SELECT id, worker_id, worker_type, status, processed_count, failed_count, last_heartbeat_at, started_at, metadata
FROM worker_jobs
WHERE id = $1;

-- name: GetWorkerStatistics :one
SELECT
    COUNT(*)::bigint AS total_workers,
    COUNT(*) FILTER (WHERE status = 'ONLINE' AND last_heartbeat_at > NOW() - INTERVAL '30 seconds')::bigint AS online_workers,
    COALESCE(SUM(processed_count), 0)::bigint AS total_processed,
    COALESCE(SUM(failed_count), 0)::bigint AS total_failed
FROM worker_jobs;

-- name: ListDeadLetterEvents :many
SELECT id, original_event_id, event_type, queue_name, payload, failure_reason, attempt_count, replayed_at, created_at
FROM dead_letter_events
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: GetDeadLetterEventByID :one
SELECT id, original_event_id, event_type, queue_name, payload, failure_reason, attempt_count, replayed_at, created_at
FROM dead_letter_events
WHERE id = $1;

-- name: MarkDeadLetterReplayed :one
UPDATE dead_letter_events
SET replayed_at = NOW()
WHERE id = $1
RETURNING id, original_event_id, event_type, queue_name, payload, failure_reason, attempt_count, replayed_at, created_at;

-- name: DeleteDeadLetterEvent :execrows
DELETE FROM dead_letter_events
WHERE id = $1;

