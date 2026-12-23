#!/usr/bin/env bash
# Runs the *.db.test.ts tests against a throwaway Postgres (Docker) with the real migrations.
# Never touches Neon. Needs docker and goose. Used locally and in CI: npm run test:db
set -euo pipefail
cd "$(dirname "$0")/.."

name="kinji-test-db-$$"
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
goose -dir ../db/migrations postgres "$admin_url" up >/dev/null

# The app role itself can't log in (NOLOGIN), so tests log in as a member with only its grants.
docker exec "$name" psql -q -U postgres -v ON_ERROR_STOP=1 \
	-c "CREATE ROLE web_test LOGIN PASSWORD 'test' IN ROLE app"

export TEST_ADMIN_URL="$admin_url"
export TEST_APP_URL="postgres://web_test:test@127.0.0.1:$port/postgres?sslmode=disable"
npx vitest run --config vitest.db.config.ts "$@"
