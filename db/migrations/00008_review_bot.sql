-- +goose Up

-- --- Columns ---

ALTER TABLE transactions ADD COLUMN reviewed_at timestamptz;
ALTER TABLE transactions ADD COLUMN llm_category text REFERENCES categories (name) ON UPDATE CASCADE;
CREATE INDEX transactions_needs_review_idx ON transactions (user_id, occurred_at) WHERE status = 'needs_review';

-- --- The review_bot role ---

CREATE ROLE review_bot NOLOGIN;
GRANT USAGE ON SCHEMA public TO review_bot;

GRANT SELECT ON transactions TO review_bot;
GRANT UPDATE (status, merchant, category, notes, reviewed_at, updated_at) ON transactions TO review_bot;

GRANT SELECT ON categories TO review_bot;
GRANT SELECT, INSERT, UPDATE ON merchant_aliases TO review_bot;

GRANT SELECT ON transaction_sources TO review_bot;
GRANT SELECT (id, source, received_at) ON capture_events TO review_bot;


-- +goose Down
REVOKE ALL ON transactions, categories, merchant_aliases, transaction_sources, capture_events FROM review_bot;
REVOKE ALL ON SCHEMA public FROM review_bot;
DROP ROLE review_bot;
DROP INDEX IF EXISTS transactions_needs_review_idx;
ALTER TABLE transactions DROP COLUMN llm_category;
ALTER TABLE transactions DROP COLUMN reviewed_at;
