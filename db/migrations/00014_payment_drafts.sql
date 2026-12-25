-- Payments typed to the bot, waiting for a tap on Add. Nothing reaches transactions before that.
-- A draft can be added for a day; the bot deletes older ones when it makes the next.

-- +goose Up
CREATE TABLE payment_drafts (
    -- Becomes the transaction's ID, so one draft can never be saved twice.
    id           uuid        PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- The Telegram card, so a correction can mark it as replaced. message_id is NULL until it is sent.
    chat_id      bigint      NOT NULL,
    message_id   bigint,
    -- As in transactions.
    occurred_at  timestamptz NOT NULL,
    merchant     text        NOT NULL,
    amount_cents bigint      NOT NULL CHECK (amount_cents > 0),
    currency     text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    direction    text        NOT NULL CHECK (direction IN ('inflow', 'outflow')),
    category     text        REFERENCES categories (name) ON UPDATE CASCADE ON DELETE SET NULL,
    notes        text,
    -- How many likely duplicates the card shows. A new one since then needs another tap.
    matches      bigint      NOT NULL DEFAULT 0,
    state        text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'added', 'cancelled', 'replaced')),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_drafts_user_created_idx ON payment_drafts (user_id, created_at DESC);

GRANT SELECT, INSERT, UPDATE, DELETE ON payment_drafts TO review_bot;
-- Only what a typed payment fills in. The bot still can't change an amount or delete a transaction.
GRANT INSERT (id, user_id, occurred_at, merchant, amount_cents, currency, direction, category, status, notes)
    ON transactions TO review_bot;

-- +goose Down
REVOKE INSERT (id, user_id, occurred_at, merchant, amount_cents, currency, direction, category, status, notes)
    ON transactions FROM review_bot;
DROP TABLE payment_drafts;
