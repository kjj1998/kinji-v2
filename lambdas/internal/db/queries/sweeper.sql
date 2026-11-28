-- name: ListStalePendingEvents :many
-- IDs of events still 'pending' that arrived before cutoff (now - 5 min, from Go), oldest
-- first, at most max_events. Read-only (role: sweeper). Matches the partial index
-- capture_events_pending_idx. Only 'pending': processing/failed events already had a
-- message (SQS retries, then the DLQ).
SELECT id
FROM capture_events
WHERE status = 'pending' AND received_at < sqlc.arg(cutoff)
ORDER BY received_at
LIMIT sqlc.arg(max_events);
