#!/usr/bin/env bash
# Black-box smoke test for the gateway. It drives the gateway over HTTP like a client and never
# reads Go source, so any correct cmd/gateway passes. Each check prints PASS/FAIL and what it SAW.
#
#   make smoke            (or: bash scripts/smoke.sh)
#
# Brings up redis + echo + gateway under its own compose project with configs/routes.smoke.yaml,
# runs the checks, and always tears everything down. Exit 0 only if every check passes.
set -uo pipefail
cd "$(dirname "$0")/.."

export COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-apigw-smoke}"
export GATEWAY_PORT="${GATEWAY_PORT:-18080}" ECHO_PORT="${ECHO_PORT:-19000}" REDIS_PORT="${REDIS_PORT:-16379}"
export GATEWAY_CONFIG=../configs/routes.smoke.yaml
DC=(docker compose -f deploy/docker-compose.yaml --profile app)
GW="http://127.0.0.1:${GATEWAY_PORT}"
RUN="smoke$$"   # unique per run, so Redis keys from an earlier run (1 min TTL) never interfere

pass=0; fail=0
ok()  { echo "PASS  $1"; pass=$((pass+1)); }
bad() { echo "FAIL  $1"; echo "      saw: $2"; fail=$((fail+1)); }
cleanup() { "${DC[@]}" down -v --remove-orphans >/dev/null 2>&1; }
trap cleanup EXIT

echo "== building and starting redis + echo + gateway (project $COMPOSE_PROJECT_NAME)"
if ! "${DC[@]}" up -d --build --wait redis echo >/tmp/$RUN.up.log 2>&1; then
  tail -20 /tmp/$RUN.up.log; echo "FAIL  stack: redis/echo did not start"; exit 1
fi
if ! "${DC[@]}" up -d --build gateway >>/tmp/$RUN.up.log 2>&1; then
  grep -E 'error|ERROR|cannot|undefined|no Go files|not found' /tmp/$RUN.up.log | tail -8
  echo "FAIL  build: the gateway image did not build (see above)"; exit 1
fi

# 1. liveness
code=000
for _ in $(seq 1 60); do code=$(curl -s -o /dev/null -w '%{http_code}' "$GW/healthz"); [ "$code" = 200 ] && break; sleep 0.5; done
if [ "$code" = 200 ]; then ok "GET /healthz -> 200"
else
  bad "GET /healthz -> 200 within 30s" "HTTP $code; gateway container: $("${DC[@]}" ps -a gateway --format '{{.State}} {{.Status}}')"
  "${DC[@]}" logs --tail 15 gateway; echo; echo "RESULT $pass passed, $((fail)) failed (stopped early)"; exit 1
fi

# 2. readiness
code=$(curl -s -o /dev/null -w '%{http_code}' "$GW/readyz")
[ "$code" = 200 ] && ok "GET /readyz -> 200 once serving" || bad "GET /readyz -> 200 once serving" "HTTP $code"

# 3. proxying reaches the backend
body=$(curl -s "$GW/echo")
echo "$body" | grep -q '"message":"echo"' && echo "$body" | grep -q '"path":"/echo"' \
  && ok "GET /echo is proxied to the echo backend" || bad "GET /echo is proxied to the echo backend" "${body:0:160}"

# 4. request id
rid=$(curl -s -D - -o /dev/null "$GW/echo" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-request-id"{print $2}')
[ -n "$rid" ] && ok "response carries X-Request-ID" || bad "response carries X-Request-ID" "no X-Request-ID header"

# 5. unknown path and wrong method
code=$(curl -s -o /dev/null -w '%{http_code}' "$GW/no-such-route")
[ "$code" = 404 ] && ok "unknown path -> 404" || bad "unknown path -> 404" "HTTP $code"
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$GW/echo")
[ "$code" = 405 ] && ok "POST on a GET-only route -> 405" || bad "POST on a GET-only route -> 405" "HTTP $code"

# 6. the rate limiter is enforced (5 per minute on /limited)
codes=""; for _ in $(seq 1 7); do codes+="$(curl -s -o /dev/null -w '%{http_code}' -H "X-API-Key: $RUN-a" "$GW/limited") "; done
[ "$codes" = "200 200 200 200 200 429 429 " ] && ok "/limited allows 5 then returns 429" \
  || bad "/limited allows 5 then returns 429" "codes: $codes"

# 7. 429 carries the limiter headers
hdr=$(curl -s -D - -o /dev/null -H "X-API-Key: $RUN-a" "$GW/limited" | tr -d '\r')
echo "$hdr" | grep -qi '^retry-after: [0-9]' && echo "$hdr" | grep -qi '^x-ratelimit-limit: 5' \
  && ok "429 carries Retry-After and X-RateLimit-Limit" \
  || bad "429 carries Retry-After and X-RateLimit-Limit" "$(echo "$hdr" | head -1) $(echo "$hdr" | grep -i -E '^(retry-after|x-ratelimit)' | tr '\n' ' ')"

# 8. limits are per key, not global
code=$(curl -s -o /dev/null -w '%{http_code}' -H "X-API-Key: $RUN-b" "$GW/limited")
[ "$code" = 200 ] && ok "a different API key is not limited by the first" || bad "a different API key is not limited by the first" "HTTP $code"

# 9. the Redis limiter holds the state (not the in-memory fallback)
n=$("${DC[@]}" exec -T redis redis-cli --raw exists "ratelimit:/limited:apikey:$RUN-a" 2>/dev/null | tr -d '\r')
[ "$n" = 1 ] && ok "limiter state lives in Redis" || bad "limiter state lives in Redis" "key ratelimit:/limited:apikey:$RUN-a exists=$n"

# 10. metrics
m=$(curl -s "$GW/metrics")
echo "$m" | grep -q '^http_requests_total' && echo "$m" | grep -q '^rate_limited_total' \
  && ok "/metrics exposes http_requests_total and rate_limited_total" \
  || bad "/metrics exposes http_requests_total and rate_limited_total" "$(echo "$m" | grep -c . ) lines, http_requests_total=$(echo "$m" | grep -c '^http_requests_total') rate_limited_total=$(echo "$m" | grep -c '^rate_limited_total')"

# 11. Redis down: keep serving and keep limiting (in-memory fallback)
"${DC[@]}" stop redis >/dev/null 2>&1
code=$(curl -s -o /dev/null -w '%{http_code}' "$GW/echo")
codes=""; for _ in $(seq 1 7); do codes+="$(curl -s -o /dev/null -w '%{http_code}' -H "X-API-Key: $RUN-c" "$GW/limited") "; done
[ "$code" = 200 ] && [ "$codes" = "200 200 200 200 200 429 429 " ] \
  && ok "with Redis stopped: still serves, still limits" \
  || bad "with Redis stopped: still serves, still limits" "/echo HTTP $code; /limited codes: $codes"

# 12. graceful shutdown: SIGTERM -> clean exit
"${DC[@]}" stop -t 15 gateway >/dev/null 2>&1
ec=$(docker inspect -f '{{.State.ExitCode}}' "$("${DC[@]}" ps -a -q gateway)" 2>/dev/null)
[ "$ec" = 0 ] && ok "SIGTERM -> gateway exits 0 (graceful shutdown)" || bad "SIGTERM -> gateway exits 0 (graceful shutdown)" "exit code $ec"

echo
echo "RESULT $pass passed, $fail failed"
[ "$fail" = 0 ]
