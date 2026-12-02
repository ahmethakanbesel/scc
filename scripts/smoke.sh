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
# Quiet hours would hold messages at night; the smoke test shouldn't depend on the clock. It turns them
# off while it runs and puts the tenant's own quiet hours back when it exits.
ORIG=$(mktemp)
curl -sf -b "$J" "$B/t/$T/settings" >"$ORIG"
quiet_hours() { # quiet_hours <file with the start and end to set>: saves them over the current settings
  curl -sf -b "$J" "$B/t/$T/settings" |
    python3 -c 'import json,sys; q=json.load(open(sys.argv[1])); s=json.load(sys.stdin); s["quiet_hours_start"]=q["quiet_hours_start"]; s["quiet_hours_end"]=q["quiet_hours_end"]; print(json.dumps(s))' "$1" |
    curl -sf -b "$J" -X PUT "$B/t/$T/settings" -H 'Content-Type: application/json' -d @- >/dev/null
}
restore() { quiet_hours "$ORIG" || echo "could not restore quiet hours of $T" >&2; rm -f "$J" "$ORIG"; }
trap restore EXIT
OFF=$(mktemp)
echo '{"quiet_hours_start":null,"quiet_hours_end":null}' >"$OFF"
quiet_hours "$OFF"
rm -f "$OFF"
# launch BRIEF: brief → plan → content → approve → launch; prints the campaign id.
launch() {
  local id v
  id=$(curl -sf -b "$J" -X POST "$B/t/$T/campaigns" -H 'Content-Type: application/json' \
    -d "$(python3 -c 'import json,sys; print(json.dumps({"brief": sys.argv[1]}))' "$1")" | json 'd["id"]')
  curl -sf -N -b "$J" -X POST "$B/t/$T/campaigns/$id/content/generate" -H 'Content-Type: application/json' -d '{}' >/dev/null
  v=$(curl -sf -b "$J" "$B/t/$T/campaigns/$id" | json 'd["version"] if d["status"] == "ready" else sys.exit("content not ready: " + d["status"])')
  v=$(curl -sf -b "$J" -X POST "$B/t/$T/campaigns/$id/approve" -H 'Content-Type: application/json' -d "{\"version\":$v}" | json 'd["version"]')
  curl -sf -b "$J" -X POST "$B/t/$T/campaigns/$id/launch" -H 'Content-Type: application/json' -d "{\"version\":$v}" >/dev/null
  echo "$id"
}
# wait_sent ID: waits until the campaign has sent messages.
wait_sent() {
  local sent
  for _ in $(seq 1 60); do
    # 409 handing_over until the handover job has given the campaign to the sender (DECISIONS.md, 39).
    sent=$(curl -sf -b "$J" "$B/t/$T/campaigns/$1/dispatch" | json 'sum(c["count"] for c in d["counts"] if c["status"] in ("sent","delivered","undelivered"))' 2>/dev/null || echo 0)
    echo "sent: $sent"
    [ "$sent" -gt 0 ] && return 0
    sleep 2
  done
  echo "nothing was sent" >&2
  return 1
}

ID=$(launch "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. İki versiyon dene, yarı yarıya.")
echo "campaign $ID"
wait_sent "$ID"

# Channel fallback (DECISIONS.md, 41): SMS when it reaches the customer, otherwise email. Customers SMS
# reached have their email skipped as not needed.
ID=$(launch "Gold uyelere yeni sezon duyurusu. Telefon numarasi varsa SMS gonder yoksa eposta gonder her ikisi de yoksa hicbir sey yapma.")
echo "fallback campaign $ID"
curl -sf -b "$J" "$B/t/$T/campaigns/$ID" | json 'd["plan"]["channel_mode"] == "first_available" and d["plan"]["channels"] == ["sms", "email"] or sys.exit("plan is not an SMS → email fallback: " + json.dumps(d["plan"]["channels"]) + " " + str(d["plan"].get("channel_mode")))' >/dev/null
wait_sent "$ID"
NOT_NEEDED=$(curl -sf -b "$J" "$B/t/$T/campaigns/$ID/dispatch" | json 'sum(c["count"] for c in d["counts"] if c["channel"] == "email" and c.get("skip_reason") == "fallback_not_needed")')
echo "email not needed: $NOT_NEEDED"
[ "$NOT_NEEDED" -gt 0 ] || { echo "no customer was left out of email after SMS reached them" >&2; exit 1; }
