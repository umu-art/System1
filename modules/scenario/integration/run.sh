#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'HELP'
Usage: bash modules/scenario/integration/run.sh [--skip-generation]
By default this creates and removes private PostgreSQL and RabbitMQ containers.
For an existing isolated, migrated and seeded test environment, set all three:
TEST_DATABASE_URL, TEST_RABBITMQ_URL, TEST_RABBITMQ_MANAGEMENT_URL.
Its dialog queues must be empty and have no other consumers.
Optional: PYTHON, DOCKER_BIN, TEST_ENGINE_DATABASE_URL, TEST_VALIDATOR_DATABASE_URL,
TEST_USER_ID. Dialog routing uses the seeded service 00000000-0000-0000-0000-000000000101. --skip-generation reuses generated OpenAPI and sqlc.
HELP
}

case "${1:-}" in
    --help|-h) usage; exit 0 ;;
    --skip-generation|'') ;;
    *) usage >&2; exit 2 ;;
esac
(( $# <= 1 )) || { usage >&2; exit 2; }

root=$(cd "$(dirname "$0")/../../.." && pwd)
python=$(realpath -s "$(command -v "${PYTHON:-python3}")")
docker=${DOCKER_BIN:-docker}
if [[ -n "${TEST_DATABASE_URL:-}${TEST_RABBITMQ_URL:-}${TEST_RABBITMQ_MANAGEMENT_URL:-}" ||
      -n "${TEST_ENGINE_DATABASE_URL:-}${TEST_VALIDATOR_DATABASE_URL:-}" ]]; then
    : "${TEST_DATABASE_URL:?An isolated test database is required}"
    : "${TEST_RABBITMQ_URL:?An isolated broker is required}"
    : "${TEST_RABBITMQ_MANAGEMENT_URL:?The broker management URL is required}"
fi
cd "$root"
if [[ "${1:-}" != --skip-generation ]]; then
    "$python" api/build.py --langs go
    (cd modules/platform && go tool sqlc generate)
fi

work=$(mktemp -d)
pids=()
containers=()
cleanup() {
    status=$?
    set +e
    for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null; done
    for pid in "${pids[@]}"; do wait "$pid" 2>/dev/null; done
    if (( status != 0 )); then
        for log in "$work"/*.log; do
            if [[ -f "$log" ]]; then tail -n 40 -v "$log" >&2; fi
        done
    fi
    if (( ${#containers[@]} )); then "$docker" rm -fv "${containers[@]}" >/dev/null; fi
    rm -rf -- "$work"
    return "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

(cd modules/platform && go build -o "$work/" ./s1-owners ./s1-dialogs)
(cd modules/scenario && go build -o "$work/" ./s1-workflow-engine ./s1-workflow-validator)

mapped_port() {
    "$docker" port "$1" "$2/tcp" | tr -d '\r' | cut -d: -f2
}

if [[ -z "${TEST_DATABASE_URL:-}" ]]; then
    pg=$("$docker" run -d --rm -p 127.0.0.1::5432 -e POSTGRES_DB=system1 \
        -e POSTGRES_USER=system1 -e POSTGRES_PASSWORD=system1 postgres:16-alpine)
    pg=${pg%$'\r'}
    containers+=("$pg")
    rabbit=$("$docker" run -d --rm -p 127.0.0.1::5672 -p 127.0.0.1::15672 \
        -e RABBITMQ_DEFAULT_USER=system1 -e RABBITMQ_DEFAULT_PASS=system1 rabbitmq:4-management-alpine)
    rabbit=${rabbit%$'\r'}
    containers+=("$rabbit")

    pg_deadline=$((SECONDS + 60))
    until "$docker" exec "$pg" pg_isready -qh 127.0.0.1 -U system1 -d system1; do
        if (( SECONDS >= pg_deadline )); then echo 'PostgreSQL startup timed out' >&2; exit 1; fi
        sleep 1
    done
    while IFS= read -r migration; do
        "$docker" exec -i "$pg" psql -q -v ON_ERROR_STOP=1 -U system1 -d system1 < "$migration"
    done < <(printf '%s\n' db/postgres/migrations/V*.sql | sort -V)
    "$docker" exec -i "$pg" psql -q -v ON_ERROR_STOP=1 -U system1 -d system1 < modules/platform/seed.sql

    "$docker" exec -i "$pg" psql -q -v ON_ERROR_STOP=1 -U system1 -d system1 <<'SQL'
CREATE ROLE workflow_engine_test LOGIN PASSWORD 'workflow_engine_test';
GRANT USAGE ON SCHEMA owners, workflow_validator, workflow TO workflow_engine_test;
GRANT SELECT ON owners.services, workflow_validator.workflows, workflow_validator.blocks TO workflow_engine_test;
GRANT SELECT, INSERT, UPDATE ON workflow.runs, workflow.inbound_messages, workflow.outbound_messages TO workflow_engine_test;
GRANT DELETE ON workflow.outbound_messages TO workflow_engine_test;
SQL
    export TEST_ENGINE_DATABASE_URL="postgres://workflow_engine_test:workflow_engine_test@127.0.0.1:$(mapped_port "$pg" 5432)/system1?sslmode=disable"
    TEST_DATABASE_URL="postgres://system1:system1@127.0.0.1:$(mapped_port "$pg" 5432)/system1?sslmode=disable"
    TEST_RABBITMQ_URL="amqp://system1:system1@127.0.0.1:$(mapped_port "$rabbit" 5672)/"
    TEST_RABBITMQ_MANAGEMENT_URL="http://127.0.0.1:$(mapped_port "$rabbit" 15672)"
fi
export TEST_DATABASE_URL TEST_RABBITMQ_URL TEST_RABBITMQ_MANAGEMENT_URL
export TEST_USER_ID="${TEST_USER_ID:-00000000-0000-0000-0000-000000000001}"
export TEST_SERVICE_ID=00000000-0000-0000-0000-000000000101

start_service() {
    local service=$1 url_var=$2 port url pid deadline
    shift 2
    port=$("$python" -c 'import socket
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    print(sock.getsockname()[1])')
    url="http://127.0.0.1:$port"
    env S1_ENV=local PORT="$port" "$@" "$work/$service" >"$work/$service.log" 2>&1 &
    pid=$!
    pids+=("$pid")
    deadline=$((SECONDS + 60))
    until curl -fs --max-time 2 "$url/readyz" >/dev/null; do
        if ! kill -0 "$pid" 2>/dev/null || (( SECONDS >= deadline )); then
            echo "$service failed readiness" >&2
            return 1
        fi
        sleep 0.25
    done
    export "$url_var=$url"
}

start_service s1-owners TEST_OWNERS_URL DATABASE_URL="$TEST_DATABASE_URL"
start_service s1-dialogs TEST_DIALOGS_URL DATABASE_URL="$TEST_DATABASE_URL" \
    OWNERS_URL="$TEST_OWNERS_URL" RABBITMQ_URL="$TEST_RABBITMQ_URL"

# Dialogs' HTTP readiness checks PostgreSQL. Wait for its queue declarations as well.
"$python" - <<'PY'
import os
import time
from urllib.parse import unquote, urlsplit

import httpx

broker = urlsplit(os.environ["TEST_RABBITMQ_URL"])
auth = unquote(broker.username), unquote(broker.password)
with httpx.Client(base_url=os.environ["TEST_RABBITMQ_MANAGEMENT_URL"], auth=auth, timeout=2) as rabbit:
    deadline = time.monotonic() + 90
    while True:
        try:
            queue = rabbit.get("/api/queues/%2F/s1.dialogs.outbound")
            if queue.status_code == 200:
                break
            if queue.status_code != 404 and queue.status_code < 500:
                queue.raise_for_status()
        except httpx.TransportError:
            pass
        if time.monotonic() >= deadline:
            raise SystemExit("Timed out waiting for s1-dialogs to declare its queues")
        time.sleep(0.5)
PY

# The Go tests run their own consumer on the shared inbound queue.
(cd modules/scenario && go test -count=1 -timeout 3m ./...)

start_service s1-workflow-validator TEST_WORKFLOW_VALIDATOR_URL \
    DATABASE_URL="${TEST_VALIDATOR_DATABASE_URL:-$TEST_DATABASE_URL}" \
    WORKFLOW_CATALOG_PATH="$root/api/src/workflow-blocks.schema.yaml"
start_service s1-workflow-engine TEST_WORKFLOW_ENGINE_URL \
    DATABASE_URL="${TEST_ENGINE_DATABASE_URL:-$TEST_DATABASE_URL}" \
    DIALOGS_URL="$TEST_DIALOGS_URL" RABBITMQ_URL="$TEST_RABBITMQ_URL"
"$python" modules/scenario/integration/workflow_dialogs.py
