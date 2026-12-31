-- The role of the chat Lambda, which answers the iPhone app's questions. It can only read, and only
-- the columns its searches use: no notes, card digits or bank messages.
-- After this runs, give it a password by hand: ALTER ROLE chat LOGIN PASSWORD '...'.

-- +goose Up
CREATE ROLE chat NOLOGIN;
GRANT USAGE ON SCHEMA public TO chat;

GRANT SELECT (id, user_id, occurred_at, merchant, merchant_raw, amount_cents, currency, direction, category)
    ON transactions TO chat;
GRANT SELECT (name, description, type) ON categories TO chat;
-- The category the user chose for a merchant before.
GRANT SELECT (user_id, raw_name, merchant, category, origin, updated_at) ON merchant_aliases TO chat;

-- +goose Down
REVOKE ALL (id, user_id, occurred_at, merchant, merchant_raw, amount_cents, currency, direction, category)
    ON transactions FROM chat;
REVOKE ALL (name, description, type) ON categories FROM chat;
REVOKE ALL (user_id, raw_name, merchant, category, origin, updated_at) ON merchant_aliases FROM chat;
REVOKE ALL ON SCHEMA public FROM chat;
DROP ROLE chat;
