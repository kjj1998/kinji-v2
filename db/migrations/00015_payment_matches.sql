-- A bank message for a payment the user already typed is attached to it, instead of creating a second
-- one. The bank's version is kept here, so "Not the same" can create the payment it would have been.

-- +goose Up
CREATE TABLE payment_matches (
    -- One match per bank message.
    capture_event_id uuid        PRIMARY KEY REFERENCES capture_events (id) ON DELETE CASCADE,
    user_id          uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- The user's own payment. Deleting it leaves nothing to split.
    transaction_id   uuid        NOT NULL REFERENCES transactions (id) ON DELETE CASCADE,
    -- What enrich would have written to transactions, with the same types and checks.
    occurred_at      timestamptz NOT NULL,
    merchant_raw     text,
    merchant         text,
    amount_cents     bigint      NOT NULL CHECK (amount_cents >= 0),
    currency         text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    direction        text        NOT NULL CHECK (direction IN ('inflow', 'outflow')),
    category         text        REFERENCES categories (name) ON UPDATE CASCADE ON DELETE SET NULL,
    llm_category     text        REFERENCES categories (name) ON UPDATE CASCADE ON DELETE SET NULL,
    card             text,
    status           text        NOT NULL CHECK (status IN ('provisional', 'needs_review')),
    confidence       real        CHECK (confidence BETWEEN 0 AND 1),
    notes            text,
    state            text        NOT NULL DEFAULT 'matched' CHECK (state IN ('matched', 'separated')),
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_matches_transaction_idx ON payment_matches (transaction_id);

GRANT INSERT ON payment_matches TO enrich;

-- "Not the same": the bot creates the bank's payment and moves the event's link to it. It still can't
-- change a saved amount or delete a transaction.
GRANT SELECT, UPDATE (state) ON payment_matches TO review_bot;
GRANT UPDATE (transaction_id) ON transaction_sources TO review_bot;
GRANT INSERT (merchant_raw, card, llm_category, confidence), UPDATE (merchant_raw, card) ON transactions TO review_bot;

-- +goose Down
REVOKE INSERT (merchant_raw, card, llm_category, confidence), UPDATE (merchant_raw, card) ON transactions FROM review_bot;
REVOKE UPDATE (transaction_id) ON transaction_sources FROM review_bot;
DROP TABLE payment_matches;
