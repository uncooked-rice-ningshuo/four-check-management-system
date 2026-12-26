#!/bin/sh
set -eu
cd "$(dirname "$0")"
rows=$(docker run --rm --network none --add-host api:127.0.0.1 \
  -v "$PWD/gateway.conf:/etc/nginx/conf.d/00-observe.conf:ro" \
  -v "$PWD/../ip-trial/nginx.conf:/etc/nginx/conf.d/default.conf:ro" \
  --entrypoint sh nginx:1.27-alpine -ec '
    mkdir -p /var/log/four-check
    echo "server { listen 8080; access_log off; location = /api/fallback { return 200 ok; } location / { add_header X-Diagnostic-ID 12345678-1234-4123-8123-123456789abc; return 200 ok; } }" >/etc/nginx/conf.d/mock.conf
    nginx -t
    nginx >/dev/null
    wget -qO /dev/null http://127.0.0.1/health/live
    wget -qO /dev/null "http://127.0.0.1/api/v1/student/private?name=private"
    wget -qO /dev/null --header "X-Request-ID: private" http://127.0.0.1/api/private
    wget -qO /dev/null http://127.0.0.1/api/fallback
    cat /var/log/four-check/api.log
  ')
printf '%s\n' "$rows" | python3 -c '
import json, re, sys
student, api, fallback = map(json.loads, sys.stdin)
for event in [student, api, fallback]:
    assert set(event) == {"time","diagnostic_id","area","method","status","duration_s"}
    assert event["status"] == 200 and event["method"] == "GET"
    assert "private" not in str(event)
assert student["area"] == "student" and api["area"] == "api"
assert student["diagnostic_id"] == "12345678-1234-4123-8123-123456789abc"
assert api["diagnostic_id"] == "12345678-1234-4123-8123-123456789abc"
assert re.fullmatch("[a-f0-9]{32}", fallback["diagnostic_id"])
print("Gateway checks passed")
'
