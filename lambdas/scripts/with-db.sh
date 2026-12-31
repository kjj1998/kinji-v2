#!/usr/bin/env bash
# Runs a command against a throwaway Postgres (Docker) with the real migrations. Never touches
# Neon. Needs docker and goose. From lambdas/:
#   bash scripts/with-db.sh go test ./internal/dbtest/
set -euo pipefail
migrations="$(cd "$(dirname "$0")/../../db/migrations" && pwd)"

name="kinji-bot-db-$$"
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT

# Port 0: Docker picks a free one, reachable from this machine only.
docker run -d --name "$name" -e POSTGRES_PASSWORD=test -p 127.0.0.1:0:5432 postgres:18 >/dev/null
port="$(docker port "$name" 5432/tcp | head -n1 | sed 's/.*://')"

# Over TCP: during setup the image runs a temporary server that only listens on its socket.
ready=""
for _ in $(seq 1 60); do
	if docker exec "$name" pg_isready -q -h 127.0.0.1 -U postgres; then
		ready=yes
		break
	fi
	sleep 0.5
done
[ -n "$ready" ] || {
	echo "Postgres did not start" >&2
	docker logs "$name" >&2
	exit 1
}

admin_url="postgres://postgres:test@127.0.0.1:$port/postgres?sslmode=disable"
migrated="$(goose -dir "$migrations" postgres "$admin_url" up 2>&1)" || {
	echo "$migrated" >&2
	exit 1
}

# The roles can't log in (NOLOGIN), so tests log in as members with only their grants.
docker exec "$name" psql -q -U postgres -v ON_ERROR_STOP=1 \
	-c "CREATE ROLE bot_test LOGIN PASSWORD 'test' IN ROLE review_bot" \
	-c "CREATE ROLE enrich_test LOGIN PASSWORD 'test' IN ROLE enrich" \
	-c "CREATE ROLE chat_test LOGIN PASSWORD 'test' IN ROLE chat"

export TEST_ADMIN_URL="$admin_url"
export TEST_BOT_URL="postgres://bot_test:test@127.0.0.1:$port/postgres?sslmode=disable"
export TEST_ENRICH_URL="postgres://enrich_test:test@127.0.0.1:$port/postgres?sslmode=disable"
export TEST_CHAT_URL="postgres://chat_test:test@127.0.0.1:$port/postgres?sslmode=disable"
"$@"
