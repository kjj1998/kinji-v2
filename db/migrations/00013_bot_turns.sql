-- The bot's short memory of typed questions, so a follow-up ("and last month?") can be understood.
-- The bot ignores rows older than 30 minutes and deletes them when the next question arrives.

-- +goose Up
CREATE TABLE bot_turns (
    -- Telegram's update_id. Telegram resends an update when the reply is slow; the key makes sure
    -- it is answered once.
    update_id  bigint      PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    question   text        NOT NULL,
    -- The searches the question led to: [{"tool": ..., "args": {...}}]. NULL until it is answered.
    searches   jsonb,
    -- The model's sentence, if it wrote one. The figures are never stored.
    reply      text,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bot_turns_user_created_idx ON bot_turns (user_id, created_at DESC);

GRANT SELECT, INSERT, DELETE ON bot_turns TO review_bot;
GRANT UPDATE (searches, reply) ON bot_turns TO review_bot;

-- +goose Down
DROP TABLE bot_turns;
