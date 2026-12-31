-- name: CreateDraft :exec
INSERT INTO payment_drafts (id, user_id, chat_id, occurred_at, merchant, amount_cents, currency, direction,
    category, notes, matches, created_at, llm_category)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(chat_id), sqlc.arg(occurred_at), sqlc.arg(merchant),
    sqlc.arg(amount_cents), sqlc.arg(currency), sqlc.arg(direction), sqlc.narg(category), sqlc.narg(notes),
    sqlc.arg(matches), sqlc.arg(created_at), sqlc.narg(llm_category));

-- name: GetDraft :one
SELECT id, user_id, chat_id, message_id, occurred_at, merchant, amount_cents, currency, direction, category,
    notes, matches, state, created_at, llm_category
FROM payment_drafts
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- LockDraft makes a second tap on the same card wait until the first is done.
-- name: LockDraft :one
SELECT id, user_id, chat_id, message_id, occurred_at, merchant, amount_cents, currency, direction, category,
    notes, matches, state, created_at, llm_category
FROM payment_drafts
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
FOR UPDATE;

-- DraftToReplace is the latest card with this merchant that is still open or was added. Cards made at
-- before don't count: they are from the same answer, which can correct two payments with one name.
-- name: DraftToReplace :one
SELECT id, user_id, chat_id, message_id, occurred_at, merchant, amount_cents, currency, direction, category,
    notes, matches, state, created_at, llm_category
FROM payment_drafts
WHERE user_id = sqlc.arg(user_id)
    AND upper(merchant) = upper(sqlc.arg(merchant)::text)
    AND created_at >= sqlc.arg(since)
    AND created_at < sqlc.arg(before)
    AND state IN ('open', 'added')
ORDER BY created_at DESC, id DESC
LIMIT 1
FOR UPDATE;

-- CloseDraft ends an open card. 0 rows means it was closed already.
-- name: CloseDraft :execrows
UPDATE payment_drafts
SET state = sqlc.arg(state)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND state = 'open';

-- name: SetDraftMessage :exec
UPDATE payment_drafts
SET message_id = sqlc.arg(message_id)::bigint
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: SetDraftCategory :exec
UPDATE payment_drafts
SET category = sqlc.arg(category)::text
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND state = 'open';

-- name: DeleteOldDrafts :exec
DELETE FROM payment_drafts
WHERE user_id = sqlc.arg(user_id) AND created_at < sqlc.arg(before);

-- SimilarTransactions is what a typed payment may duplicate: the same amount, currency and direction
-- in the given days, whatever its status, but not the draft's own transaction. At most 3, closest in time first; match_count is all of them.
-- name: SimilarTransactions :many
SELECT occurred_at, merchant, amount_cents, currency, count(*) OVER () AS match_count
FROM transactions
WHERE user_id = sqlc.arg(user_id)
    AND id <> sqlc.arg(draft_id)
    AND amount_cents = sqlc.arg(amount_cents)
    AND currency = sqlc.arg(currency)
    AND direction = sqlc.arg(direction)
    AND occurred_at >= sqlc.arg(start_at)
    AND occurred_at <  sqlc.arg(end_at)
ORDER BY abs(extract(epoch FROM occurred_at - sqlc.arg(occurred_at)::timestamptz)), id
LIMIT 3;

-- RememberedCategory is the category the user chose for a merchant, found by its bank name or its
-- clean name. The model's own guesses (origin llm) don't count.
-- name: RememberedCategory :one
SELECT category
FROM merchant_aliases
WHERE user_id = sqlc.arg(user_id)
    AND origin = 'user'
    AND (raw_name = sqlc.arg(name)::text OR upper(merchant) = sqlc.arg(name)::text)
ORDER BY (raw_name = sqlc.arg(name)::text) DESC, updated_at DESC
LIMIT 1;

-- name: InsertTypedPayment :exec
INSERT INTO transactions (id, user_id, occurred_at, merchant, amount_cents, currency, direction, category, status, notes)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(occurred_at), sqlc.arg(merchant), sqlc.arg(amount_cents),
    sqlc.arg(currency), sqlc.arg(direction), sqlc.arg(category), 'confirmed', sqlc.narg(notes));
