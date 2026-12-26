#!/bin/bash

# Starts the whole system for local development: databases in Docker, the three Go services and
# the React frontend. Press Ctrl+C to stop everything it started.

set -euo pipefail
cd "$(dirname "$0")"

pids=()
cleanup() {
    trap - EXIT INT TERM
    echo ""
    echo "--- Shutting down ---"
    for pid in ${pids[@]+"${pids[@]}"}; do
        kill "$pid" 2>/dev/null || true
    done
    docker compose down
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ ! -f .env ]; then
    cp .env.example .env
    echo "-> Created .env. DRY_RUN is on, so messages are logged instead of sent."
fi

# Run with POSTGRES_PORT=5433 if something else already uses 5432.
export POSTGRES_PORT="${POSTGRES_PORT:-5432}"
export DATABASE_URL="host=localhost user=user password=password dbname=notifications_db port=$POSTGRES_PORT sslmode=disable"

echo "-> Starting PostgreSQL, RabbitMQ and Redis, and waiting until they are ready..."
docker compose up -d --wait

echo "-> Building the Go services..."
mkdir -p bin
go build -o bin/ ./cmd/...

echo "-> Starting the Go services..."
./bin/user_preference_service &
pids+=($!)
# It creates the user tables, so let it finish before the others connect.
ready=""
for _ in $(seq 30); do
    if curl -sf -o /dev/null http://localhost:8081/v1/users; then ready=1; break; fi
    sleep 1
done
[ -n "$ready" ] || { echo "The user preference service did not start. See the log above."; exit 1; }
./bin/notification_service &
pids+=($!)
./bin/sender_service &
pids+=($!)

if [ ! -d frontend/node_modules ]; then
    echo "-> Installing frontend packages..."
    npm ci --prefix frontend
fi

echo "-> Starting the frontend. Press Ctrl+C to stop everything."
npm run dev --prefix frontend
