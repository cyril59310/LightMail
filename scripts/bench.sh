#!/usr/bin/env bash
# Measures LightMail in Docker with the reference limits (1 CPU, 512 MiB,
# GOMEMLIMIT=384MiB, read-only root FS) against devmail, the in-memory test
# mail server, in another container of the same network.
#
#   bash scripts/bench.sh                 # 1 account x 10 000 messages
#   bash scripts/bench.sh 100000          # 1 account x 100 000 messages
#   bash scripts/bench.sh 10000 3         # 3 accounts x 10 000 messages
#
# Prints the synchronisation time, API latencies (p50 / p95), and memory and
# CPU sampled with docker stats. Everything it creates is removed at the end.
set -euo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash on Windows: keep container paths as is

MESSAGES=${1:-10000}
ACCOUNTS=${2:-1}
NET=lm-bench
IMAGE=lightmail:bench
PASS=bench-password-1234
ROOT=$(cd "$(dirname "$0")/.." && pwd)
if command -v cygpath >/dev/null; then ROOT=$(cygpath -m "$ROOT"); fi
SRC=$ROOT/backend
STATS=$(mktemp)

cleanup() {
  [[ -n ${SAMPLER:-} ]] && kill "$SAMPLER" 2>/dev/null || true
  docker rm -f lm-bench-app lm-bench-devmail >/dev/null 2>&1 || true
  docker volume rm lm-bench-data lm-bench-share >/dev/null 2>&1 || true
  docker network rm $NET >/dev/null 2>&1 || true
  rm -f "$STATS"
}
trap cleanup EXIT
cleanup

stats() { docker stats --no-stream --format '{{.MemUsage}};{{.CPUPerc}}' lm-bench-app; }

echo "==> Building $IMAGE"
docker build -q -t $IMAGE "$ROOT" >/dev/null
docker network create $NET >/dev/null

echo "==> Starting devmail ($ACCOUNTS account(s) x $MESSAGES messages)"
docker run -d --name lm-bench-devmail --network $NET --network-alias devmail \
  -v "$SRC:/src" -v lm-gomod:/go/pkg/mod -v lm-bench-share:/share -w /src golang:1.27 \
  go run ./cmd/devmail -imap 0.0.0.0:1993 -smtp 0.0.0.0:1465 -hostnames devmail \
  -messages "$MESSAGES" -accounts "$ACCOUNTS" -ca /share/ca.pem >/dev/null
until docker logs lm-bench-devmail 2>&1 | grep -q "devmail ready"; do sleep 1; done

echo "==> Starting LightMail"
docker run -d --name lm-bench-app --network $NET --network-alias lightmail \
  --cpus 1 --memory 512m -e GOMEMLIMIT=384MiB --read-only --tmpfs /tmp:size=64m \
  --cap-drop ALL --security-opt no-new-privileges:true \
  -v lm-bench-data:/data \
  -e LIGHTMAIL_PUBLIC_URL=http://lightmail:8080 -e LIGHTMAIL_ADMIN_PASSWORD=$PASS \
  -e LIGHTMAIL_MASTER_KEY="$(docker run --rm $IMAGE gen-key)" -e LIGHTMAIL_LOG_LEVEL=warn \
  $IMAGE >/dev/null
until [[ $(docker inspect -f '{{.State.Health.Status}}' lm-bench-app) == healthy ]]; do sleep 1; done
sleep 10
echo "==> Idle, no account: $(stats)"

(while true; do stats >>"$STATS"; done) &
SAMPLER=$!

echo "==> Measuring"
docker run --rm --network $NET -v "$SRC:/src" -v lm-gomod:/go/pkg/mod -v lm-bench-share:/share -w /src golang:1.27 \
  go run ./cmd/bench -url http://lightmail:8080 -password $PASS \
  -accounts "$ACCOUNTS" -messages "$MESSAGES" -ca /share/ca.pem

kill "$SAMPLER" 2>/dev/null || true
SAMPLER=
echo
echo "==> Peak during the run (docker stats, memory includes the SQLite page cache):"
awk -F';' '{ split($1, m, " / "); v = m[1]; n = v + 0;
  if (v ~ /GiB/) n *= 1024; else if (v ~ /KiB/) n /= 1024;
  c = $2 + 0; if (n > mm) mm = n; if (c > cc) cc = c }
  END { printf "   memory %.1f MiB, CPU %.0f %% of a core\n", mm, cc }' "$STATS"
sleep 20
echo "==> Idle after the run: $(stats)"
