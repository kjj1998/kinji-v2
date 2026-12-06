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