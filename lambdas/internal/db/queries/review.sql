-- name: ListPendingReviews :many
SELECT id, occurred_at, merchant_raw, merchant, amount_cents, currency, direction,
       category, card, confidence, notes
FROM transactions
WHERE user_id = sqlc.arg(user_id) AND status = 'needs_review'
ORDER BY occurred_at, id            -- id breaks ties so paging is stable
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);


-- name: CountPendingReviews :one
SELECT count(*)
FROM transactions
WHERE user_id = sqlc.arg(user_id) 
    AND status = 'needs_review'
    AND occurred_at >= sqlc.arg(start_at)
    AND occurred_at < sqlc.arg(end_at);

-- name: GetTransactionForReview :one
SELECT id, occurred_at, merchant_raw, merchant, amount_cents, currency, direction,
       category, card, confidence, notes, status, reviewed_at
FROM transactions
WHERE user_id = sqlc.arg(user_id) AND id = sqlc.arg(id);

-- name: ApproveTransaction :execrows
UPDATE transactions
SET status = 'provisional', reviewed_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND status = 'needs_review'
    AND category IS NOT NULL;

-- name: CorrectCategory :execrows
UPDATE transactions
SET category    = sqlc.arg(category)::text,
    status      = 'provisional',
    reviewed_at = now(),
    updated_at  = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND status = 'needs_review';

-- name: RememberMerchant :exec
INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin)
VALUES (sqlc.arg(user_id), sqlc.arg(raw_name), sqlc.arg(merchant), sqlc.arg(category), 'user')
ON CONFLICT (user_id, raw_name) DO UPDATE
SET merchant = EXCLUDED.merchant, 
    category = EXCLUDED.category,
    origin = 'user', 
    updated_at = now();

-- name: ListCategoryNames :many
SELECT name, type
FROM categories
ORDER BY name;

-- name: SpendingByCategory :many
SELECT t.category,
       t.currency,
       SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents
                            ELSE -t.amount_cents END)::bigint AS total_cents,
       count(*) AS txn_count
FROM transactions t
JOIN categories c ON c.name = t.category AND c.type = 'expense'
WHERE t.user_id = sqlc.arg(user_id)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
GROUP BY t.category, t.currency
ORDER BY t.currency, total_cents DESC;


-- name: SpendingTotal :many
SELECT t.currency,
       SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents
                            ELSE -t.amount_cents END)::bigint AS total_cents,
       count(*) AS txn_count
FROM transactions t
JOIN categories c ON c.name = t.category AND c.type = 'expense'
WHERE t.user_id = sqlc.arg(user_id)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
    AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
    AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
GROUP BY t.currency
ORDER BY t.currency;

-- name: TopTransactions :many
SELECT t.id, t.occurred_at, t.merchant, t.amount_cents, t.currency, t.category
FROM transactions t
JOIN categories c ON c.name = t.category AND c.type = 'expense'
WHERE t.user_id = sqlc.arg(user_id)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
    AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
    AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
    AND t.direction = 'outflow'
ORDER BY CASE WHEN sqlc.arg(highest)::bool THEN -t.amount_cents ELSE t.amount_cents END, t.occurred_at, t.id LIMIT sqlc.arg(row_limit);

-- name: ListTransactions :many
SELECT t.id, t.occurred_at, t.merchant, t.amount_cents, t.currency, t.direction, t.category
FROM transactions t
JOIN categories c ON c.name = t.category AND c.type = 'expense'
WHERE t.user_id = sqlc.arg(user_id)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
    AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
    AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
ORDER BY t.occurred_at DESC, t.id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListExpenseCategories :many
SELECT name, description 
FROM categories 
WHERE type = 'expense' 
ORDER BY name;