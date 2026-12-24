-- name: LinkTelegram :exec
INSERT INTO telegram_links (telegram_user_id, user_id)
VALUES (
    sqlc.arg(telegram_user_id),
    sqlc.arg(user_id)
);

-- name: GetUserIDByTelegramID :one
SELECT user_id 
FROM telegram_links
WHERE telegram_user_id = sqlc.arg(telegram_user_id);

-- name: GetTelegramIDByUserID :one
SELECT telegram_user_id
FROM telegram_links
WHERE user_id = sqlc.arg(user_id);

-- UseLinkCode deletes a link code and returns whose it was, or no row if it is unknown, used or
-- expired. Run it with LinkTelegram in one transaction.
-- name: UseLinkCode :one
DELETE FROM telegram_link_codes
WHERE code_hash = sqlc.arg(code_hash) AND expires_at > now()
RETURNING user_id;
