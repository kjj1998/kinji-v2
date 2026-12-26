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


-- The merchant filter, here and below, also searches the bank's name: a payment the user typed keeps
-- their name for it.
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
    AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\'
        OR t.merchant_raw ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
GROUP BY t.currency
ORDER BY t.currency;

-- TopTransactions is the highest or lowest payments, at most row_limit in each currency: cents of
-- different currencies can't be compared.
-- name: TopTransactions :many
SELECT id, occurred_at, merchant, amount_cents, currency, category
FROM (
    SELECT t.id, t.occurred_at, t.merchant, t.amount_cents, t.currency, t.category,
        row_number() OVER (
            PARTITION BY t.currency
            ORDER BY CASE WHEN sqlc.arg(highest)::bool THEN -t.amount_cents ELSE t.amount_cents END, t.occurred_at, t.id
        ) AS place
    FROM transactions t
    JOIN categories c ON c.name = t.category AND c.type = 'expense'
    WHERE t.user_id = sqlc.arg(user_id)
        AND t.occurred_at >= sqlc.arg(start_at)
        AND t.occurred_at <  sqlc.arg(end_at)
        AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
        AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\'
        OR t.merchant_raw ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
        AND t.direction = 'outflow'
) ranked
WHERE place <= sqlc.arg(row_limit)::int
ORDER BY currency, place;

-- name: ListTransactions :many
SELECT t.id, t.occurred_at, t.merchant, t.amount_cents, t.currency, t.direction, t.category
FROM transactions t
JOIN categories c ON c.name = t.category AND c.type = 'expense'
WHERE t.user_id = sqlc.arg(user_id)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
    AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
    AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\'
        OR t.merchant_raw ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
ORDER BY t.occurred_at DESC, t.id DESC
LIMIT sqlc.arg(row_limit);

-- SpendingBreakdown is spending per category or per merchant, under SpendingTotal's rules. An
-- empty group_name is payments without a merchant. At most 20 rows, shared between currencies from
-- the biggest down, so a trip can't push out the rest; group_count is how many there are in all.
-- name: SpendingBreakdown :many
WITH sums AS (
    SELECT COALESCE(CASE WHEN sqlc.arg(group_by)::text = 'category' THEN t.category ELSE t.merchant END, '')::text AS group_name,
           t.currency,
           SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents
                                ELSE -t.amount_cents END)::bigint AS total_cents,
           count(*) AS txn_count
    FROM transactions t
    JOIN categories c ON c.name = t.category AND c.type = 'expense'
    WHERE t.user_id = sqlc.arg(user_id)
        AND t.occurred_at >= sqlc.arg(start_at)
        AND t.occurred_at <  sqlc.arg(end_at)
        AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
        AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\'
        OR t.merchant_raw ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
    GROUP BY 1, t.currency
), ranked AS (
    SELECT group_name, currency, total_cents, txn_count,
           count(*) OVER () AS group_count,
           row_number() OVER (PARTITION BY currency ORDER BY total_cents DESC, group_name) AS place
    FROM sums
    ORDER BY place, currency
    LIMIT 20
)
SELECT group_name, currency, total_cents, txn_count, group_count
FROM ranked
ORDER BY currency, place;

-- CompareSpending is spending in two periods, per currency, with the change from the earlier to the
-- later one. has_percent is false when there is nothing to take a percentage of.
-- name: CompareSpending :many
WITH sums AS (
    SELECT t.currency,
           COALESCE(SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents ELSE -t.amount_cents END)
               FILTER (WHERE t.occurred_at >= sqlc.arg(start_at) AND t.occurred_at < sqlc.arg(end_at)), 0)::bigint AS later_cents,
           COALESCE(SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents ELSE -t.amount_cents END)
               FILTER (WHERE t.occurred_at >= sqlc.arg(earlier_start_at) AND t.occurred_at < sqlc.arg(earlier_end_at)), 0)::bigint AS earlier_cents,
           count(*) FILTER (WHERE t.occurred_at >= sqlc.arg(start_at) AND t.occurred_at < sqlc.arg(end_at)) AS later_count,
           count(*) FILTER (WHERE t.occurred_at >= sqlc.arg(earlier_start_at) AND t.occurred_at < sqlc.arg(earlier_end_at)) AS earlier_count
    FROM transactions t
    JOIN categories c ON c.name = t.category AND c.type = 'expense'
    WHERE t.user_id = sqlc.arg(user_id)
        AND ((t.occurred_at >= sqlc.arg(start_at) AND t.occurred_at < sqlc.arg(end_at))
            OR (t.occurred_at >= sqlc.arg(earlier_start_at) AND t.occurred_at < sqlc.arg(earlier_end_at)))
        AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
        AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\'
        OR t.merchant_raw ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
    GROUP BY t.currency
)
SELECT currency,
       later_cents,
       earlier_cents,
       (later_cents - earlier_cents)::bigint AS diff_cents,
       (earlier_cents > 0)::bool AS has_percent,
       (CASE WHEN earlier_cents > 0
             THEN round(100.0 * (later_cents - earlier_cents) / earlier_cents)
             ELSE 0 END)::bigint AS percent,
       later_count,
       earlier_count
FROM sums
ORDER BY currency;

-- CompareSpendingGroups is the categories or merchants whose spending changed most between two
-- periods: at most 5 per currency, biggest change first, unchanged ones left out.
-- name: CompareSpendingGroups :many
WITH sums AS (
    SELECT COALESCE(CASE WHEN sqlc.arg(group_by)::text = 'category' THEN t.category ELSE t.merchant END, '')::text AS group_name,
           t.currency,
           COALESCE(SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents ELSE -t.amount_cents END)
               FILTER (WHERE t.occurred_at >= sqlc.arg(start_at) AND t.occurred_at < sqlc.arg(end_at)), 0)::bigint AS later_cents,
           COALESCE(SUM(CASE t.direction WHEN 'outflow' THEN t.amount_cents ELSE -t.amount_cents END)
               FILTER (WHERE t.occurred_at >= sqlc.arg(earlier_start_at) AND t.occurred_at < sqlc.arg(earlier_end_at)), 0)::bigint AS earlier_cents
    FROM transactions t
    JOIN categories c ON c.name = t.category AND c.type = 'expense'
    WHERE t.user_id = sqlc.arg(user_id)
        AND ((t.occurred_at >= sqlc.arg(start_at) AND t.occurred_at < sqlc.arg(end_at))
            OR (t.occurred_at >= sqlc.arg(earlier_start_at) AND t.occurred_at < sqlc.arg(earlier_end_at)))
        AND (sqlc.narg(category)::text IS NULL OR t.category = sqlc.narg(category))
        AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\'
        OR t.merchant_raw ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')
    GROUP BY 1, t.currency
), ranked AS (
    SELECT group_name, currency, later_cents, earlier_cents,
           row_number() OVER (PARTITION BY currency ORDER BY abs(later_cents - earlier_cents) DESC, group_name) AS place
    FROM sums
    WHERE later_cents <> earlier_cents
)
SELECT group_name,
       currency,
       later_cents,
       earlier_cents,
       (later_cents - earlier_cents)::bigint AS diff_cents
FROM ranked
WHERE place <= 5
ORDER BY currency, place;

-- IncomeTotal is money coming in, per category: type income is earned, type credit is cashback,
-- interest and rebates. Transfers never count.
-- name: IncomeTotal :many
SELECT c.name AS category,
       c.type,
       t.currency,
       SUM(CASE t.direction WHEN 'inflow' THEN t.amount_cents
                            ELSE -t.amount_cents END)::bigint AS total_cents,
       count(*) AS txn_count
FROM transactions t
JOIN categories c ON c.name = t.category AND c.type IN ('income', 'credit')
WHERE t.user_id = sqlc.arg(user_id)
    AND t.occurred_at >= sqlc.arg(start_at)
    AND t.occurred_at <  sqlc.arg(end_at)
GROUP BY c.name, c.type, t.currency
ORDER BY c.type DESC, t.currency, total_cents DESC, c.name;
