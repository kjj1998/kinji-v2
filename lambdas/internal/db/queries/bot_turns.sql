-- ClaimTurn records a typed question before it is answered. 0 rows means Telegram resent an
-- update the bot already has.
-- name: ClaimTurn :execrows
INSERT INTO bot_turns (update_id, user_id, question)
VALUES (sqlc.arg(update_id), sqlc.arg(user_id), sqlc.arg(question))
ON CONFLICT (update_id) DO NOTHING;

-- name: FinishTurn :exec
UPDATE bot_turns
SET searches = sqlc.arg(searches), reply = sqlc.narg(reply)
WHERE update_id = sqlc.arg(update_id) AND user_id = sqlc.arg(user_id);

-- RecentTurns is the latest answered questions, oldest first.
-- name: RecentTurns :many
SELECT update_id, question, searches, reply
FROM (
    SELECT update_id, question, searches, reply, created_at
    FROM bot_turns
    WHERE user_id = sqlc.arg(user_id)
        AND created_at >= sqlc.arg(since)
        AND searches IS NOT NULL
    ORDER BY created_at DESC, update_id DESC
    LIMIT sqlc.arg(row_limit)
) latest
ORDER BY created_at, update_id;

-- name: DeleteOldTurns :exec
DELETE FROM bot_turns
WHERE user_id = sqlc.arg(user_id) AND created_at < sqlc.arg(before);
