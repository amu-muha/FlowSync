-- name: GetOrderAnalytics :one
SELECT
    COUNT(*)::bigint AS total_orders,
    COUNT(*) FILTER (WHERE status = 'PENDING')::bigint AS pending_orders,
    COUNT(*) FILTER (WHERE status = 'PROCESSING')::bigint AS processing_orders,
    COUNT(*) FILTER (WHERE status = 'CONFIRMED')::bigint AS confirmed_orders,
    COUNT(*) FILTER (WHERE status = 'FAILED')::bigint AS failed_orders,
    COUNT(*) FILTER (WHERE status = 'CANCELLED')::bigint AS cancelled_orders,
    COUNT(*) FILTER (WHERE status = 'COMPLETED')::bigint AS completed_orders,
    COALESCE(SUM(total_amount) FILTER (WHERE status IN ('CONFIRMED', 'COMPLETED')), 0)::bigint AS total_revenue_cents
FROM orders;

-- name: GetFailureAnalytics :one
SELECT
    (SELECT COUNT(*)::bigint FROM orders WHERE status = 'FAILED') AS failed_orders,
    (SELECT COUNT(*)::bigint FROM events WHERE status = 'FAILED') AS failed_events,
    (SELECT COUNT(*)::bigint FROM dead_letter_events) AS dead_letter_count,
    (SELECT COUNT(*)::bigint FROM dead_letter_events WHERE replayed_at IS NULL) AS unreplayed_dlq_count,
    (SELECT COUNT(*)::bigint FROM webhook_events WHERE status IN ('FAILED', 'REJECTED')) AS failed_webhooks;

-- name: CountUnpublishedOutboxEvents :one
SELECT COUNT(*)::bigint AS unpublished_count
FROM outbox_events
WHERE published_at IS NULL;

