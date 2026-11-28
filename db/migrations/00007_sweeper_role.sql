-- sweeper finds capture events stuck in 'pending' and sends their IDs to the enrich queue again.
-- It reads three columns and writes nothing: enrich owns every status change.
-- Created NOLOGIN so no password lands in git. Enable it by hand when step 16 needs it:
--   ALTER ROLE sweeper WITH LOGIN PASSWORD '<generated>';
-- No access to payloads, users, api_tokens or any transaction table.

-- +goose Up
CREATE ROLE sweeper NOLOGIN;
GRANT USAGE ON SCHEMA public TO sweeper;
GRANT SELECT (id, status, received_at) ON capture_events TO sweeper;

-- +goose Down
REVOKE ALL ON capture_events FROM sweeper;
REVOKE ALL ON SCHEMA public FROM sweeper;
DROP ROLE sweeper;