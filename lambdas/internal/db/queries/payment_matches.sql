-- LockUserPayments makes matching a bank message, adding a typed payment and undoing a match wait for
-- each other, per user, until the transaction ends.
-- name: LockUserPayments :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(user_id)::uuid::text, 0));

-- FindMatch is the payment a bank message is about: one the user added, with no bank message yet and
-- not noted as cash. The closest in time wins.
-- name: FindMatch :one
SELECT t.id
FROM transactions t
WHERE t.user_id = sqlc.arg(user_id)
    AND t.amount_cents = sqlc.arg(amount_cents)
    AND t.currency = sqlc.arg(currency)
    AND t.direction = sqlc.arg(direction)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
    AND t.merchant_raw IS NULL
    AND NOT EXISTS (SELECT 1 FROM transaction_sources s WHERE s.transaction_id = t.id)
    AND coalesce(t.notes, '') !~* '\mcash\M'
ORDER BY abs(extract(epoch FROM t.occurred_at - sqlc.arg(occurred_at)::timestamptz)), t.id
LIMIT 1
FOR UPDATE OF t;

-- name: AttachBankDetails :exec
UPDATE transactions
SET merchant_raw = sqlc.narg(merchant_raw), card = sqlc.narg(card), updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: InsertPaymentMatch :exec
INSERT INTO payment_matches (capture_event_id, user_id, transaction_id, occurred_at, merchant_raw, merchant,
    amount_cents, currency, direction, category, llm_category, card, status, confidence, notes)
VALUES (sqlc.arg(capture_event_id), sqlc.arg(user_id), sqlc.arg(transaction_id), sqlc.arg(occurred_at),
    sqlc.narg(merchant_raw), sqlc.narg(merchant), sqlc.arg(amount_cents), sqlc.arg(currency), sqlc.arg(direction),
    sqlc.narg(category), sqlc.narg(llm_category), sqlc.narg(card), sqlc.arg(status), sqlc.narg(confidence),
    sqlc.narg(notes));

-- GetPaymentMatch is a match, the user's payment as it is now, and the payment the bank message is
-- linked to: the bank's own once separated, NULL if that was deleted.
-- name: GetPaymentMatch :one
SELECT m.capture_event_id, m.transaction_id, m.merchant_raw, m.card, m.state,
    t.occurred_at, t.merchant, t.amount_cents, t.currency, t.direction, t.category, t.notes,
    s.transaction_id AS linked_id
FROM payment_matches m
JOIN transactions t ON t.id = m.transaction_id
LEFT JOIN transaction_sources s ON s.capture_event_id = m.capture_event_id
WHERE m.capture_event_id = sqlc.arg(capture_event_id) AND m.user_id = sqlc.arg(user_id);

-- LockPaymentMatch locks the user's payment too, so it can't be deleted halfway through.
-- name: LockPaymentMatch :one
SELECT m.*
FROM payment_matches m
JOIN transactions t ON t.id = m.transaction_id
WHERE m.capture_event_id = sqlc.arg(capture_event_id) AND m.user_id = sqlc.arg(user_id)
FOR UPDATE OF t, m;

-- name: MoveSource :execrows
UPDATE transaction_sources
SET transaction_id = sqlc.arg(transaction_id)
WHERE capture_event_id = sqlc.arg(capture_event_id);

-- name: MarkMatchSeparated :exec
UPDATE payment_matches
SET state = 'separated'
WHERE capture_event_id = sqlc.arg(capture_event_id) AND user_id = sqlc.arg(user_id);
