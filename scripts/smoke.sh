#!/bin/sh
# Smoke test against the running stack: sign in, brief → plan → content → approve → launch, then wait
# until messages were sent. Uses the seeded demo admin and the mock LLM and provider.
set -eu
B=${B:-http://localhost:8080/api}
T=${T:-acme-moda}
J=$(mktemp)
json() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }

curl -sf -c "$J" -X POST "$B/auth/login" -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"admin"}' >/dev/null
# Quiet hours would hold messages at night; the smoke test shouldn't depend on the clock.
curl -sf -b "$J" "$B/t/$T/settings" | python3 -c 'import json,sys; s=json.load(sys.stdin); s["quiet_hours_start"]=None; s["quiet_hours_end"]=None; print(json.dumps(s))' |
  curl -sf -b "$J" -X PUT "$B/t/$T/settings" -H 'Content-Type: application/json' -d @- >/dev/null
ID=$(curl -sf -b "$J" -X POST "$B/t/$T/campaigns" -H 'Content-Type: application/json' \
  -d '{"brief":"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'"'"'daki kullanıcılara %30 indirim hatırlatması gönder. İki versiyon dene, yarı yarıya."}' | json 'd["id"]')
echo "campaign $ID"
curl -sf -N -b "$J" -X POST "$B/t/$T/campaigns/$ID/content/generate" -H 'Content-Type: application/json' -d '{}' >/dev/null
V=$(curl -sf -b "$J" "$B/t/$T/campaigns/$ID" | json 'd["version"] if d["status"] == "ready" else sys.exit("content not ready: " + d["status"])')
V=$(curl -sf -b "$J" -X POST "$B/t/$T/campaigns/$ID/approve" -H 'Content-Type: application/json' -d "{\"version\":$V}" | json 'd["version"]')
curl -sf -b "$J" -X POST "$B/t/$T/campaigns/$ID/launch" -H 'Content-Type: application/json' -d "{\"version\":$V}" >/dev/null
for i in $(seq 1 60); do
  # 409 handing_over until the handover job has given the campaign to the sender (DECISIONS.md, 39).
  SENT=$(curl -sf -b "$J" "$B/t/$T/campaigns/$ID/dispatch" | json 'sum(c["count"] for c in d["counts"] if c["status"] in ("sent","delivered","undelivered"))' 2>/dev/null || echo 0)
  echo "sent: $SENT"
  [ "$SENT" -gt 0 ] && exit 0
  sleep 2
done
echo "nothing was sent" >&2
exit 1
