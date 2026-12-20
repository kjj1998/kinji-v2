-- app is the web app's role: Better Auth's tables, and the dashboard, transactions, review and
-- settings pages for the logged-in user (docs/superpowers/specs/2026-12-19-web-app-design.md).
-- Created NOLOGIN so no password lands in git. Enable it by hand before the first deploy:
--   ALTER ROLE app WITH LOGIN PASSWORD '<generated>';
-- No access to capture_events (raw payloads) or transaction_sources (FK cascades on delete run
-- with the table owner's rights, so deleting a transaction needs no grant there).

-- +goose Up
CREATE ROLE app NOLOGIN;
GRANT USAGE ON SCHEMA public TO app;

-- Better Auth reads the user on login. Sign-up is disabled, so no INSERT; it may update the
-- profile columns only.
GRANT SELECT ON users TO app;
GRANT UPDATE (name, username, display_username, image, email_verified, updated_at) ON users TO app;
GRANT SELECT, INSERT, UPDATE, DELETE ON session, account, verification TO app;

-- Edit, add and delete transactions. Column-level UPDATE keeps user_id, merchant_raw, card,
-- currency, confidence and llm_category (the original LLM guess, kept as a label) unchangeable.
GRANT SELECT, INSERT, DELETE ON transactions TO app;
GRANT UPDATE (merchant, category, amount_cents, direction, occurred_at, notes, status, reviewed_at, updated_at)
    ON transactions TO app;

-- Settings pages: categories (global) and the user's merchant aliases.
GRANT SELECT, INSERT, UPDATE, DELETE ON categories, merchant_aliases TO app;

-- Ingest tokens: list, create and revoke. Every column but token_hash is readable: the page never
-- needs the hash, and it can't be changed. Column SELECT on id still covers INSERT ... RETURNING id.
GRANT SELECT (id, user_id, name, scope, created_at, last_used_at, revoked_at) ON api_tokens TO app;
GRANT INSERT ON api_tokens TO app;
GRANT UPDATE (revoked_at) ON api_tokens TO app;

-- Show and remove the Telegram link; the bot creates it (telegram_link_codes comes in slice 5).
GRANT SELECT, DELETE ON telegram_links TO app;

-- +goose Down
-- Table-level REVOKE also removes the column-level grants.
REVOKE ALL ON users, session, account, verification, transactions, categories, merchant_aliases,
    api_tokens, telegram_links FROM app;
REVOKE ALL ON SCHEMA public FROM app;
DROP ROLE app;
