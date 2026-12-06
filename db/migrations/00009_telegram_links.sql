-- +goose Up
CREATE TABLE telegram_links (
    telegram_user_id bigint      PRIMARY KEY CHECK (telegram_user_id > 0),
    user_id          uuid        NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    created_at       timestamptz NOT NULL DEFAULT now()
);

GRANT SELECT ON telegram_links TO review_bot;
GRANT SELECT, INSERT ON telegram_links TO mint_token;

-- +goose Down
DROP TABLE telegram_links;
