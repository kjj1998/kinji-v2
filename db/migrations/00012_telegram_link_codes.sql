-- Linking Telegram from the web app: the settings page stores the hash of a single-use code, and
-- the bot swaps the code (/start <code>) for a telegram_links row.

-- +goose Up
CREATE TABLE telegram_link_codes (
    -- SHA-256 of the code. The code itself is never stored.
    code_hash  bytea       PRIMARY KEY CHECK (octet_length(code_hash) = 32),
    -- One code per user: a new one replaces the last.
    user_id    uuid        NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

GRANT SELECT, INSERT, DELETE ON telegram_link_codes TO app;
GRANT SELECT, DELETE ON telegram_link_codes TO review_bot;
GRANT INSERT ON telegram_links TO review_bot;

-- +goose Down
REVOKE INSERT ON telegram_links FROM review_bot;
DROP TABLE telegram_link_codes;
