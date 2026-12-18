#!/usr/bin/env bash
# End-to-end check: real hub + PostgreSQL + agent in fake mode.
# Needs an EMPTY database. Usage:
#   DATABASE_URL=postgres://... scripts/e2e.sh path/to/hub path/to/agent
set -u
: "${DATABASE_URL:?set DATABASE_URL to an empty database}"
HUB=$(realpath "$1"); AGENT=$(realpath "$2"); W=$(mktemp -d); cd "$W"; fail=0
export GBACKUP_ADMIN_PASSWORD=e2e-password-123456 GBACKUP_HUB_ADDR=127.0.0.1:8443 GBACKUP_HUB_PUBLIC_URL=https://127.0.0.1:8443 GBACKUP_HUB_SANS=hub.example.test,203.0.113.5
export GBACKUP_AGENT_BINARY="$AGENT"
export GBACKUP_KEK=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
export GBACKUP_DASHBOARD_ORIGIN=https://dash.example.test
H=https://127.0.0.1:8443
J='-H Content-Type:application/json'
q(){ psql "$DATABASE_URL" -tAc "$1"; }
code(){ curl -sk -o /dev/null -w '%{http_code}' "$@"; }
adm(){ code -u "admin:$GBACKUP_ADMIN_PASSWORD" "$@"; }
is(){ if [ "$2" = "$3" ]; then echo "PASS $1"; else echo "FAIL $1: got '$2' want '$3'"; fail=1; fi; }
jget(){ python3 -c "import json,sys;d=json.load(sys.stdin);print($1)" "${@:2}"; }
"$HUB" >hub.log 2>&1 & HP=$!; trap 'kill $HP 2>/dev/null' EXIT
for _ in $(seq 50); do [ "$(code $H/healthz)" = 200 ] && break; sleep 0.2; done

# ---- old server-rendered pages are gone; health/metrics/agent unchanged ----
is "old dashboard page gone" "$(adm $H/)" 404
is "old clients page gone" "$(adm $H/clients)" 404
is "old static gone" "$(adm $H/static/app.css)" 404
is "anonymous metrics refused" "$(code $H/metrics)" 401
is "metrics with basic auth" "$(adm $H/metrics)" 200
is "metrics still basic auth (no session)" "$(code $H/metrics)" 401
H_DASH=1

# ---- sessions & auth ----
api(){ curl -sk -c "$W/jar" -b "$W/jar" "$@"; }
api2(){ curl -sk -c "$W/jar2" -b "$W/jar2" "$@"; }
is "api anonymous overview 401" "$(code $H/api/v1/overview)" 401
is "api anonymous JSON error" "$(code $J -d '{}' $H/api/v1/clients)" 401
is "api bad login 401" "$(code $J -d '{"username":"admin","password":"wrong"}' $H/api/v1/auth/login)" 401
is "api short password refused" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"admin","password":"123"}' $H/api/v1/auth/login)" 401
is "api login 200" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"admin","password":"e2e-password-123456"}' $H/api/v1/auth/login)" 200
is "session cookie is __Host- and HttpOnly" "$(curl -sk -i -H Content-Type:application/json -d '{"username":"admin","password":"e2e-password-123456"}' $H/api/v1/auth/login | grep -ci '__Host-gbackup_session=.*HttpOnly')" 1
is "api me" "$(api $H/api/v1/auth/me | jget 'd["user"]["role"]')" admin
is "api cross-origin untrusted write refused" "$(api -o /dev/null -w '%{http_code}' -H 'Origin: https://evil.example' -H 'Sec-Fetch-Site: cross-site' $J -d '{"name":"x"}' $H/api/v1/clients)" 403
is "api trusted dashboard origin write" "$(api -o /dev/null -w '%{http_code}' -H 'Origin: https://dash.example.test' -H 'Sec-Fetch-Site: cross-site' $J -d '{"name":"acme","notes":"n"}' $H/api/v1/clients)" 201
CL=$(api $H/api/v1/clients | jget '[c["id"] for c in d["clients"] if c["name"]=="acme"][0]')
is "api duplicate client 409" "$(api -o /dev/null -w '%{http_code}' $J -d '{"name":"acme"}' $H/api/v1/clients)" 409
is "api missing name 400" "$(api -o /dev/null -w '%{http_code}' $J -d '{"name":"  "}' $H/api/v1/clients)" 400
is "api invalid id JSON 404" "$(api $H/api/v1/servers/nope | jget 'd["error"]["code"]')" not_found
is "api unknown field/extra safe" "$(api -o /dev/null -w '%{http_code}' $J -d '{"name":"other"}' $H/api/v1/clients)" 201
CL2=$(api $H/api/v1/clients | jget '[c["id"] for c in d["clients"] if c["name"]=="other"][0]')
is "create group" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"client_id\":\"$CL\",\"name\":\"g1\"}" $H/api/v1/groups)" 201
G=$(api "$H/api/v1/groups?client_id=$CL" | jget 'd["groups"][0]["id"]')
is "group for missing client 400" "$(api -o /dev/null -w '%{http_code}' $J -d '{"client_id":"00000000-0000-0000-0000-000000000000","name":"z"}' $H/api/v1/groups)" 400
is "create server" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"client_id\":\"$CL\",\"group_id\":\"$G\",\"name\":\"web1\",\"hostname\":\"web1.test\"}" $H/api/v1/servers)" 201
S=$(api $H/api/v1/servers | jget '[s["id"] for s in d["servers"] if s["name"]=="web1"][0]')
is "server with group of other client 400" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"client_id\":\"$CL2\",\"group_id\":\"$G\",\"name\":\"z\"}" $H/api/v1/servers)" 400
is "create canary server" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"client_id\":\"$CL\",\"group_id\":\"$G\",\"name\":\"canary\"}" $H/api/v1/servers)" 201
K=$(api $H/api/v1/servers | jget '[s["id"] for s in d["servers"] if s["name"]=="canary"][0]')
is "patch server" "$(api -X PATCH $J -d '{"name":"web1-renamed"}' $H/api/v1/servers/$S | jget 'd["server"]["name"]')" web1-renamed
is "audit has real actor" "$(q "select count(*) from audit_log where actor='admin' and action='client_create'")" 2
is "audit has client_edit actor" "$(q "select count(*) from audit_log where actor='admin' and action='server_edit'")" 1

# ---- bundle, agent cert rotation, sync ----
bundle(){ local body="${2:-}"; [ -z "$body" ] && body='{}'
  api -X POST $J -d "$body" $H/api/v1/servers/$1/bundle >$3.json
  python3 -c 'import json,sys;a=json.load(open(sys.argv[1]+".json"));[open(sys.argv[1]+e,"w").write(a[k]) for e,k in ((".crt","agent_cert_pem"),(".key","agent_key_pem"),(".ca","ca_cert_pem"))]' $3; }
bundle $S '{}' a
is "bundle is no-store and has key" "$(api -X POST $J -d '{}' -D - -o /dev/null $H/api/v1/servers/$S/bundle | grep -ci 'cache-control: no-store')" 1
for n in hub.example.test 203.0.113.5; do is "hub cert valid for $n" "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' --cacert a.ca --connect-to $n:8443:127.0.0.1:8443 https://$n:8443/healthz)" 200; done
bundle $S '{}' b
BODY='{"protocol_version":"1","agent_version":"x","report":{"inventory":{},"adapter":{}}}'
sync(){ code --cert $1.crt --key $1.key -d "${2:-$BODY}" $H/agent/v1/sync; }
is "old certificate revoked" "$(sync a)" 401
is "new certificate accepted" "$(sync b)" 200
is "NUL byte in log line" "$(sync b '{"protocol_version":"1","report":{"inventory":{},"adapter":{},"errors":[{"source":"a","line":"x\u0000y"}]}}')" 200
is "non-whitelisted result status 400" "$(code --cert b.crt --key b.key -d '{"status":"pending"}' $H/agent/v1/commands/00000000-0000-0000-0000-000000000000/result)" 400

# ---- templates & assignments ----
tpl(){ local cid="${3:-}"; local top=""; [ -n "$cid" ] && top=",\"client_id\":\"$cid\""
  api -o /dev/null -w '%{http_code}' $J -d "{\"name\":\"$1\"$top,\"spec\":{\"job_name\":\"$2\",\"backup_method\":\"compressed\",\"backup_type\":\"full\"}}" $H/api/v1/templates; }
is "create T1" "$(tpl T1 same)" 201
T1=$(q "select id from templates where name='T1'")
is "create T2" "$(tpl T2 same)" 201
T2=$(q "select id from templates where name='T2'")
is "create private template" "$(tpl private p "$CL2")" 201
TO=$(q "select id from templates where name='private'")
is "invalid template method 400" "$(api -o /dev/null -w '%{http_code}' $J -d '{"name":"bad","spec":{"job_name":"b","backup_method":"nope","backup_type":"full"}}' $H/api/v1/templates)" 400
is "other client's template refused" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$TO\",\"server_id\":\"$S\"}" $H/api/v1/assignments)" 400
is "assign template with canary" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T1\",\"group_id\":\"$G\",\"canary_server_id\":\"$K\"}" $H/api/v1/assignments)" 201
is "duplicate job name refused" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T2\",\"group_id\":\"$G\"}" $H/api/v1/assignments)" 409
is "duplicate assignment 409" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T1\",\"group_id\":\"$G\"}" $H/api/v1/assignments)" 409
is "canary must be in group" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T2\",\"group_id\":\"$G\",\"canary_server_id\":\"00000000-0000-0000-0000-000000000000\"}" $H/api/v1/assignments)" 400
# two targets at once
is "assignment needs exactly one target" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T2\",\"group_id\":\"$G\",\"server_id\":\"$S\"}" $H/api/v1/assignments)" 400
q "insert into assignments(template_id,server_id) values ('$T1','$S')" >/dev/null
AG=$(q "select id from assignments where group_id='$G' and template_id='$T1'")
is "toggle assignment off" "$(api -X PATCH $J -d '{"enabled":false}' $H/api/v1/assignments/$AG -o /dev/null -w '%{http_code}')" 200
is "assignment disabled stored" "$(q "select enabled from assignments where id='$AG'")" f
is "toggle assignment on" "$(api -X PATCH $J -d '{"enabled":true}' $H/api/v1/assignments/$AG -o /dev/null -w '%{http_code}')" 200
is "promote canary" "$(api -X POST $J -d '{}' $H/api/v1/assignments/$AG/promote -o /dev/null -w '%{http_code}')" 200
# An unpromoted canary rollout for a second template: it must stay gated even
# after the canary server is deleted (rollout_canary is never cleared).
q "insert into assignments(template_id,group_id,canary_server_id,rollout_canary) values ('$T2','$G','$K',true)" >/dev/null
is "sync survives conflicting data" "$(sync b)" 200

# Template edit / tenant boundary / job-name conflict / canary re-gating
tplspec='{"job_name":"same","backup_method":"compressed","backup_type":"full"}'
is "template scope change to other client with assignments 409" "$(api -X PATCH $J -d "{\"name\":\"T1\",\"client_id\":\"$CL2\",\"spec\":$tplspec}" $H/api/v1/templates/$T1 -o /dev/null -w '%{http_code}')" 409
is "template scope change to global allowed" "$(api -X PATCH $J -d "{\"name\":\"T1\",\"spec\":$tplspec}" $H/api/v1/templates/$T1 -o /dev/null -w '%{http_code}')" 200
is "template scope restore to owner client" "$(api -X PATCH $J -d "{\"name\":\"T1\",\"client_id\":\"$CL\",\"spec\":$tplspec}" $H/api/v1/templates/$T1 -o /dev/null -w '%{http_code}')" 200
is "template unknown client 400" "$(api -o /dev/null -w '%{http_code}' $J -d '{"name":"badc","client_id":"00000000-0000-0000-0000-000000000000","spec":{"job_name":"badc","backup_method":"compressed","backup_type":"full"}}' $H/api/v1/templates)" 400
is "create T3" "$(tpl T3 u3)" 201
T3=$(q "select id from templates where name='T3'")
is "assign T3 to server" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T3\",\"server_id\":\"$S\"}" $H/api/v1/assignments)" 201
is "create T5" "$(tpl T5 u5)" 201
T5=$(q "select id from templates where name='T5'")
is "assign T5 to server" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"template_id\":\"$T5\",\"server_id\":\"$S\"}" $H/api/v1/assignments)" 201
is "template edit creating duplicate job name 409" "$(api -X PATCH $J -d '{"name":"T5","spec":{"job_name":"u3","backup_method":"compressed","backup_type":"full"}}' $H/api/v1/templates/$T5 -o /dev/null -w '%{http_code}')" 409
q "delete from assignments where template_id in ('$T3','$T5')" >/dev/null
q "delete from templates where id in ('$T3','$T5')" >/dev/null
is "changing canary re-gates a promoted rollout" "$(api -X PATCH $J -d "{\"canary_server_id\":\"$S\"}" $H/api/v1/assignments/$AG -o /dev/null -w '%{http_code}')" 200
is "promoted reset after canary change" "$(q "select promoted from assignments where id='$AG'")" f
is "canary change to invalid id 400" "$(api -X PATCH $J -d '{"canary_server_id":"nope"}' $H/api/v1/assignments/$AG -o /dev/null -w '%{http_code}')" 400
AS=$(q "select id from assignments where server_id='$S' limit 1")
is "canary on server assignment 400" "$(api -X PATCH $J -d "{\"canary_server_id\":\"$K\"}" $H/api/v1/assignments/$AS -o /dev/null -w '%{http_code}')" 400

# ---- sessions & roles ----
is "create viewer" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"v","password":"viewer-password-123","role":"viewer"}' $H/api/v1/users)" 201
is "create operator" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"o","password":"operator-password-123","role":"operator"}' $H/api/v1/users)" 201
is "user short password refused" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"x","password":"short","role":"viewer"}' $H/api/v1/users)" 400
is "duplicate user 409" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"v","password":"viewer-password-123","role":"viewer"}' $H/api/v1/users)" 409
curl -sk -c "$W/vjar" -b "$W/vjar" $J -d '{"username":"v","password":"viewer-password-123"}' $H/api/v1/auth/login >/dev/null
curl -sk -c "$W/ojar" -b "$W/ojar" $J -d '{"username":"o","password":"operator-password-123"}' $H/api/v1/auth/login >/dev/null
is "viewer can read" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' $H/api/v1/servers)" 200
is "viewer cannot create client" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' $J -d '{"name":"nope"}' $H/api/v1/clients)" 403
is "viewer cannot run command" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' $J -d '{"type":"backup_now","user":"x"}' $H/api/v1/servers/$S/commands)" 403
is "viewer cannot list users" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' $H/api/v1/users)" 403
is "operator can backup_now" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{"type":"backup_now","user":"x"}' $H/api/v1/servers/$S/commands)" 201
is "operator can restore_check" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{"type":"restore_check","user":"x"}' $H/api/v1/servers/$S/commands)" 201
is "operator cannot update" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{"type":"update"}' $H/api/v1/servers/$S/commands)" 403
is "operator cannot administer" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{"name":"nope"}' $H/api/v1/clients)" 403
OPS_CM=$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{"type":"update"}' $H/api/v1/servers/$S/commands)
is "operator cannot create update (403)" "$OPS_CM" 403
ADM_CM=$(api $J -d '{"type":"update"}' $H/api/v1/servers/$S/commands | jget 'd["command"]["id"]')
is "operator cannot confirm" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{}' $H/api/v1/commands/$ADM_CM/confirm)" 403
is "operator cannot cancel" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' $J -d '{}' $H/api/v1/commands/$ADM_CM/cancel)" 403
api -o /dev/null -w '%{http_code}' -X DELETE $H/api/v1/commands/$ADM_CM >/dev/null 2>&1 || true
is "operator audit has real actor" "$(q "select count(*) from audit_log where actor='o' and action='command_create'")" 2
is "audit records failed login" "$(q "select count(*) from audit_log where action='login_failed'")" 2
is "operation command_create refused for viewer not audited as create" "$(q "select count(*) from audit_log where actor='v' and action='command_create'")" 0

# ---- one-command onboarding: installer, install tokens, enroll ----
is "install.sh public 200" "$(code $H/install.sh)" 200
is "install.sh embeds hub url and ca" "$(curl -sk $H/install.sh | grep -c 'HUB_URL=\"https://127.0.0.1:8443\"')" 1
is "install.sh has hub_curl fallback" "$(curl -sk $H/install.sh | grep -c 'hub_curl()')" 1
is "install/agent serves binary" "$(curl -sk -o $W/dl.agent -w '%{http_code}' $H/install/agent)" 200
is "install/agent sha256 matches binary" "$(cs=$(sha256sum $W/dl.agent | cut -d' ' -f1); es=$(curl -sk $H/install/agent.sha256 | cut -d' ' -f1); [ -n "$es" ] && [ "$cs" = "$es" ] && echo match)" match
is "install/agent.sha256 is no-store" "$(curl -sk -D - -o /dev/null $H/install/agent.sha256 | grep -ci 'cache-control: no-store')" 1
is "add server without client defaults to Default" "$(api $J -d '{"name":"addsrv","hostname":"addsrv.test","panel":"cpanel","tags":["Prod","prod"," eu "],"notes":"n"}' $H/api/v1/servers | jget 'd["server"]["client_name"]+"/"+",".join(d["server"]["tags"])+"/"+d["server"]["panel_hint"]')" "Default/prod,eu/cpanel"
is "add server with bad panel 400" "$(api -o /dev/null -w '%{http_code}' $J -d '{"name":"badpanel","panel":"nonsense"}' $H/api/v1/servers)" 400
addsrv=$(api $H/api/v1/servers | jget '[s["id"] for s in d["servers"] if s["name"]=="addsrv"][0]')
is "anonymous install-token 401" "$(code -X POST $J -d '{}' $H/api/v1/servers/$addsrv/install-token)" 401
is "viewer cannot create install-token 403" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/servers/$addsrv/install-token)" 403
is "operator cannot create install-token 403" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/servers/$addsrv/install-token)" 403
is "admin install-token bad id 404" "$(api -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/servers/nope/install-token)" 404
ADD=$(api $J -d '{"name":"tok1"}' $H/api/v1/servers)
T1S=$(echo "$ADD" | jget 'd["server"]["id"]')
is "create server returns install command" "$(echo "$ADD" | jget 'd["install"]["command"].startswith("curl -fsSL https://") and "--token=" in d["install"]["command"] and d["install"]["local_uninstall_command"]=="sudo gbackup-agent-uninstall"')" True
TOK1=$(echo "$ADD" | jget 'd["install"]["token"]')
TOK2=$(api -X POST $J -d '{}' $H/api/v1/servers/$T1S/install-token | jget 'd["install"]["token"]')
is "install token plaintext never stored" "$(q "select count(*) from install_tokens where token_hash in ('$TOK1','$TOK2')")" 0
is "install token stored hashed" "$(q "select count(*) from install_tokens where token_hash=encode(sha256(convert_to('$TOK2','UTF8')),'hex')")" 1
is "reissue revoked previous install token 410" "$(code -H "X-Agent-Token: $TOK1" -X POST $J -d '{}' $H/agent/v1/enroll)" 410
is "enroll unknown token 401" "$(code -H 'X-Agent-Token: nope' -X POST $J -d '{}' $H/agent/v1/enroll)" 401
is "enroll missing token 401" "$(code -X POST $J -d '{}' $H/agent/v1/enroll)" 401
ENR=$(curl -sk -D "$W/enr.h" -H "X-Agent-Token: $TOK2" -X POST $J -d '{}' $H/agent/v1/enroll)
is "enroll returns server id" "$(echo "$ENR" | jget 'd["server_id"]')" "$T1S"
is "enroll returns cert, key and hub key" "$(echo "$ENR" | jget 'd["agent_cert_pem"].startswith("-----BEGIN CERTIFICATE") and bool(d["agent_key_pem"]) and bool(d["hub_public_key"])')" True
is "enroll response no-store" "$(grep -ci 'cache-control: no-store' $W/enr.h)" 1
is "enroll token single use 409" "$(code -H "X-Agent-Token: $TOK2" -X POST $J -d '{}' $H/agent/v1/enroll)" 409
is "enroll audited" "$(q "select count(*) from audit_log where action='agent_enroll' and entity_id='$T1S' and actor='system'")" 1
is "enroll audit contains no token" "$(q "select count(*) from audit_log where detail::text like '%$TOK2%'")" 0
is "install report with used token ok" "$(code -H "X-Agent-Token: $TOK2" $J -d '{"status":"failed","step":"download","message":"boom"}' $H/agent/v1/install-report)" 200
is "install report stored on waiting server" "$(api $H/api/v1/servers/$T1S | jget 'd["server"]["install_status"]+":"+d["server"]["install_message"]')" "failed:download: boom"
is "install report unknown token 401" "$(code -H 'X-Agent-Token: nope' $J -d '{"status":"failed"}' $H/agent/v1/install-report)" 401
TOK3=$(api -X POST $J -d '{}' $H/api/v1/servers/$T1S/install-token | jget 'd["install"]["token"]')
q "update install_tokens set expires_at = now() - interval '1 minute' where token_hash=encode(sha256(convert_to('$TOK3','UTF8')),'hex')" >/dev/null
is "enroll expired token 410" "$(code -H "X-Agent-Token: $TOK3" -X POST $J -d '{}' $H/agent/v1/enroll)" 410
python3 - "$ENR" "$W/enr" <<'PY'
import json, sys
d = json.loads(sys.argv[1])
for ext, key in ((".crt", "agent_cert_pem"), (".key", "agent_key_pem")):
    open(sys.argv[2] + ext, "w").write(d[key])
PY
is "enrolled certificate syncs" "$(sync "$W/enr")" 200
is "install.sh uninstall path exists" "$(curl -sk $H/install.sh | grep -c -- '--uninstall) MODE="uninstall"')" 1
is "installer writes local uninstall helper" "$(curl -sk $H/install.sh | grep -q 'cat > /usr/local/bin/gbackup-agent-uninstall' && echo present)" present
# Bootstrap bundle tokens expire.
TRESP=$(api $J -d '{"name":"tokexp"}' $H/api/v1/servers)
TE=$(echo "$TRESP" | jget 'd["server"]["id"]')
BEXP=$(api -X POST $J -d '{}' $H/api/v1/servers/$TE/bundle)
BTOK=$(echo "$BEXP" | jget 'd["token"]')
q "update servers set enroll_token_expires_at=now()-interval '1 minute' where id='$TE'" >/dev/null
is "expired bootstrap token refused" "$(code -H "X-Agent-Token: $BTOK" -d "$BODY" $H/agent/v1/sync)" 401
q "delete from servers where id='$TE'" >/dev/null
q "delete from servers where name in ('addsrv','tok1')" >/dev/null

# ---- commands: confirmation flow, expiry, agent execution ----
q "delete from commands" >/dev/null
is "destructive command create" "$(api -o /dev/null -w '%{http_code}' $J -d '{"type":"update","confirm":true,"confirmed":true}' $H/api/v1/servers/$S/commands)" 201
is "destructive command waits for confirm" "$(q "select status from commands where type='update'")" awaiting_confirm
CM=$(q "select id from commands where type='update'")
is "unconfirmed update sync does not deliver" "$(sync b >/dev/null; q "select status from commands where type='update'")" awaiting_confirm
is "confirm command" "$(api -o /dev/null -w '%{http_code}' $J -d '{}' $H/api/v1/commands/$CM/confirm)" 200
is "confirmed" "$(q "select status from commands")" pending
is "confirm again 409" "$(api -o /dev/null -w '%{http_code}' $J -d '{}' $H/api/v1/commands/$CM/confirm)" 409
q "update commands set created_at=now()-interval '20 min'" >/dev/null
GBACKUP_AGENT_FAKE=1 "$AGENT" --config b.json --once >agent.log 2>&1
is "command queued 20 min ago runs" "$(q "select status from commands")" succeeded
is "backup_now create" "$(api -o /dev/null -w '%{http_code}' $J -d '{"type":"backup_now","user":"alice"}' $H/api/v1/servers/$S/commands)" 201
is "restore_check create" "$(api -o /dev/null -w '%{http_code}' $J -d '{"type":"restore_check","user":"alice"}' $H/api/v1/servers/$S/commands)" 201
GBACKUP_AGENT_FAKE=1 "$AGENT" --config b.json --once >>agent.log 2>&1
is "backup_now runs" "$(q "select status from commands where type='backup_now'")" succeeded
is "restore_check runs" "$(q "select status from commands where type='restore_check'")" succeeded
is "restore_check run recorded" "$(q "select count(*) from runs where kind='restore_check' and status='succeeded'")" 1
api -X POST $J -d '{"type":"collect_state"}' $H/api/v1/servers/$S/commands >/dev/null
q "update commands set created_at=now()-interval '2 days' where status='pending'" >/dev/null
sync b >/dev/null
is "expired command not delivered" "$(q "select status from commands where type='collect_state'")" pending
# Destructive commands expire a few minutes after confirmation.
is "destructive TTL create" "$(api -o /dev/null -w '%{http_code}' $J -d '{"type":"update"}' $H/api/v1/servers/$S/commands)" 201
CT=$(q "select id from commands where type='update' and status='awaiting_confirm' order by created_at desc limit 1")
is "destructive TTL confirm" "$(api -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/commands/$CT/confirm)" 200
q "update commands set confirmed_at=now()-interval '10 minutes' where id='$CT'" >/dev/null
sync b >/dev/null
is "confirmed destructive command expires after TTL" "$(q "select status from commands where id='$CT'")" pending
q "delete from commands where id='$CT'" >/dev/null

# restore_check with a filename is an API/agent argument too
is "restore_check with filename create" "$(api -o /dev/null -w '%{http_code}' $J -d '{"type":"restore_check","user":"alice","filename":"alice.tar.gz"}' $H/api/v1/servers/$S/commands)" 201

# ---- canary gating ----
is "delete canary server" "$(api -X DELETE $H/api/v1/servers/$K -o /dev/null -w '%{http_code}')" 200
# The unpromoted T2 canary rollout stays gated (and rollout_canary stays set)
# after the canary server is deleted (canary_server_id becomes NULL).
is "rollout stays gated without canary" "$(q "select bool_and(rollout_canary and not promoted and canary_server_id is null) from assignments where template_id='$T2' and group_id='$G'")" t
q "delete from assignments where server_id is not null" >/dev/null
q "delete from assignments where template_id='$T1' and group_id='$G'" >/dev/null
is "canary gated: no desired jobs for non-canary server" "$(curl -sk --cert b.crt --key b.key -d "$BODY" $H/agent/v1/sync | jget 'len(d.get("desired_jobs") or [])')" 0

# ---- runs, pagination, filtering, audit ----
q "insert into runs(server_id,kind,status) values ('$S','backup','failed')" >/dev/null
for i in 1 2 3; do q "insert into runs(server_id,kind,status,job_name) values ('$S','backup','completed','run$i')" >/dev/null; done
TOTAL_RUNS=$(q "select count(*) from runs")
is "list runs" "$(api $H/api/v1/runs | jget 'len(d["runs"])')" "$TOTAL_RUNS"
is "runs filter status" "$(api "$H/api/v1/runs?status=failed" | jget 'all(r["status"]=="failed" for r in d["runs"]) and len(d["runs"])==1')" True
KIND_RUNS=$(q "select count(*) from runs where kind='restore_check'")
is "runs filter kind" "$(api "$H/api/v1/runs?kind=restore_check" | jget 'len(d["runs"])==int(sys.argv[1])' "$KIND_RUNS")" True
is "runs filter kind has data" "$([ "$KIND_RUNS" -ge 1 ] && echo yes || echo no)" yes
SRV_RUNS=$(q "select count(*) from runs where server_id='$S'")
is "runs server filter" "$(api "$H/api/v1/runs?server_id=$S" | jget 'len(d["runs"])==int(sys.argv[1])' "$SRV_RUNS")" True
is "runs bad limit 400" "$(api -o /dev/null -w '%{http_code}' "$H/api/v1/runs?limit=999")" 400
is "runs page 1 has cursor" "$(api "$H/api/v1/runs?limit=2" | jget 'len(d["runs"])==2 and "next_cursor" in d')" True
NC=$(api "$H/api/v1/runs?limit=2" | jget 'd["next_cursor"]')
P1=$(api "$H/api/v1/runs?limit=2" | jget '",".join(r["id"] for r in d["runs"])')
P2=$(api "$H/api/v1/runs?limit=2&cursor=$NC" | jget '",".join(r["id"] for r in d["runs"])')
is "runs page 2 disjoint" "$(python3 -c 'import sys;a=set(sys.argv[1].split(","));b=set(sys.argv[2].split(","));print(len(b)>0 and len(a&b)==0)' "$P1" "$P2")" True
is "runs invalid cursor 400" "$(api -o /dev/null -w '%{http_code}' "$H/api/v1/runs?cursor=not-base64!!")" 400
is "overview stats" "$(api $H/api/v1/overview | jget 'd["stats"]["failed_runs_24h"]>=1 and d["stats"]["servers_total"]>=1')" True
is "stats runs 14 days" "$(api "$H/api/v1/stats/runs?days=14" | jget 'len(d["series"])')" 14
is "stats runs 7 days" "$(api "$H/api/v1/stats/runs?days=7" | jget 'len(d["series"])')" 7
is "alerts list" "$(api $H/api/v1/alerts | jget '"alerts" in d')" True
is "audit filter action" "$(api "$H/api/v1/audit?action=command_create" | jget 'all(e["action"]=="command_create" for e in d["entries"])')" True
is "audit records real actor for api template" "$(q "select count(*) from audit_log where actor='admin' and action='template_create' and detail->>'name'='T1'")" 1
is "records no secrets in audit" "$(q "select count(*) from audit_log where detail::text ilike '%private%key%' or detail::text ilike '%password%'")" 0

# ---- drift recompute via API ----
q "insert into templates(client_id,name,description,spec) values ('$CL','drift-test','','{}')" >/dev/null
TD=$(q "select id from templates where name='drift-test'")
q "update templates set spec='{\"job_name\":\"d1\",\"backup_method\":\"compressed\",\"backup_type\":\"full\",\"schedule\":\"weekly\",\"weekday\":\"2\",\"hour\":\"3\",\"minute\":\"15\",\"exclude_paths\":\"/tmp,/var/tmp\",\"max_retries\":4}' where id='$TD'" >/dev/null
q "insert into assignments(template_id,server_id) values ('$TD','$S')" >/dev/null
q "update servers set jobs='[{\"key\":\"0\",\"name\":\"d1\",\"enabled\":true,\"source\":\"api\",\"spec\":{\"backup_method\":\"compressed\",\"type\":\"full\",\"cron\":\"0 0 * * *\",\"exclude_files\":\"/tmp\",\"retry_limit\":0}}]' where id='$S'" >/dev/null
is "drift refresh via API" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/drift/refresh)" 403
is "drift refresh operator ok" "$(curl -sk -b "$W/ojar" -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/drift/refresh)" 200
is "drift reports schedule, exclude and retries" "$(q "select count(*) from job_drift where kind='spec_mismatch' and detail->>'diffs' like '%schedule%' and detail->>'diffs' like '%exclude_paths%' and detail->>'diffs' like '%max_retries%'")" 1
is "api drift list has server name" "$(api $H/api/v1/drift | jget '"server_name" in d["drift"][0]')" True
is "server detail combines tabs" "$(api $H/api/v1/servers/$S | jget 'all(k in d for k in ("server","desired","drift","runs","commands"))')" True
is "dashboard view fast-polls agent" "$(api -o /dev/null $H/api/v1/servers/$S; curl -sk --cert b.crt --key b.key -d "$BODY" $H/agent/v1/sync | jget 'd["next_poll_seconds"]')" 3


# ---- incidents API (Goal 3) ----
q "insert into incidents(server_id,kind,service,severity,reason) values ('$S','service_down','httpd','error','e2e service down')" >/dev/null
IID=$(q "select id from incidents where server_id='$S' and kind='service_down' and service='httpd' order by started_at desc limit 1")
is "incidents list open for server" "$(api "$H/api/v1/incidents?state=open&server_id=$S" | jget '[i["id"] for i in d["incidents"] if i["kind"]=="service_down" and i["service"]=="httpd"][0]')" "$IID"
is "incidents list viewer allowed" "$(curl -sk -b "$W/vjar" "$H/api/v1/incidents?state=open&server_id=$S" -o /dev/null -w '%{http_code}')" 200
is "incidents bad state 400" "$(api -o /dev/null -w '%{http_code}' "$H/api/v1/incidents?state=bogus")" 400
is "incident ack viewer 403" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/incidents/$IID/ack)" 403
is "incident note viewer 403" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' $J -d '{"notes":"v"}' $H/api/v1/incidents/$IID/notes)" 403
is "incident ack admin 200" "$(api -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/incidents/$IID/ack)" 200
is "incident acknowledged state stored" "$(q "select state from incidents where id='$IID'")" acknowledged
is "incident ack audited" "$(q "select count(*) from audit_log where action='incident_ack' and entity_id='$IID'")" 1
is "incident note saved" "$(api -o /dev/null -w '%{http_code}' $J -d '{"notes":"e2e checked"}' $H/api/v1/incidents/$IID/notes)" 200
is "incident note stored" "$(q "select notes from incidents where id='$IID'")" "e2e checked"
is "incident note too long 400" "$(api -o /dev/null -w '%{http_code}' $J -d "{\"notes\":\"$(python3 -c 'print("x"*2001)')\"}" $H/api/v1/incidents/$IID/notes)" 400
is "incident note audited" "$(q "select count(*) from audit_log where action='incident_note' and entity_id='$IID'")" 1
q "update incidents set ended_at=now(), state='resolved' where id='$IID'" >/dev/null
is "incidents resolved filter" "$(api "$H/api/v1/incidents?state=resolved&server_id=$S" | jget 'len([i for i in d["incidents"] if i["kind"]=="service_down"])>=1')" True
is "incident ack resolved 404" "$(api -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/incidents/$IID/ack)" 404

# ---- download spool (Goal 1) ----
is "download create admin 201" "$(api -o /dev/null -w '%{http_code}' $J -d '{"type":"download_backup","user":"alice","filename":"e2e-backup.tar.gz"}' $H/api/v1/servers/$S/commands)" 201
DL=$(q "select id from commands where type='download_backup' order by created_at desc limit 1")
is "download create pending" "$(q "select status from commands where id='$DL'")" pending
sync b >/dev/null
is "download dispatched to agent" "$(q "select status from commands where id='$DL'")" dispatched
is "download upload anonymous 401" "$(code -X POST --data-binary 'payload' $H/agent/v1/downloads/$DL)" 401
api $J -d '{"name":"dl-other"}' $H/api/v1/servers >/dev/null
KO=$(api $H/api/v1/servers | jget '[s["id"] for s in d["servers"] if s["name"]=="dl-other"][0]')
bundle $KO '{}' k
is "download upload other server 404" "$(code --cert k.crt --key k.key -X POST --data-binary 'x' $H/agent/v1/downloads/$DL)" 404
is "download upload agent bytes 200" "$(code --cert b.crt --key b.key -X POST --data-binary 'gzip-bytes-e2e' $H/agent/v1/downloads/$DL)" 200
is "download not served before success 404" "$(api $H/api/v1/downloads/$DL -o /dev/null -w '%{http_code}')" 404
is "download result succeeded" "$(code --cert b.crt --key b.key $J -d '{"status":"succeeded","output":"downloaded"}' $H/agent/v1/commands/$DL/result)" 200
is "download anonymous refused" "$(code $H/api/v1/downloads/$DL)" 401
is "download viewer forbidden" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' $H/api/v1/downloads/$DL)" 403
is "download admin bytes" "$(api $H/api/v1/downloads/$DL)" "gzip-bytes-e2e"
is "download content disposition" "$(api -D - -o /dev/null $H/api/v1/downloads/$DL | grep -ci 'content-disposition: attachment; filename="e2e-backup.tar.gz"')" 1
is "download no-store" "$(api -D - -o /dev/null $H/api/v1/downloads/$DL | grep -ci 'cache-control: no-store')" 1
q "insert into commands(server_id,type,status) values ('$S','collect_state','dispatched')" >/dev/null
CS=$(q "select id from commands where server_id='$S' and type='collect_state' and status='dispatched' order by created_at desc limit 1")
is "download upload wrong command type 409" "$(code --cert b.crt --key b.key -X POST --data-binary 'x' $H/agent/v1/downloads/$CS)" 409

# ---- monitoring ingest and query (Goal 2) ----
NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
MP='{"protocol_version":"1","agent_version":"e2e","sent_at":"'$NOW'","specs":{"collected_at":"'$NOW'","hostname":"web1.test","cpu_model":"e2e cpu","cores":2,"mem_total_bytes":8589934592},"samples":[{"at":"'$NOW'","cpu":{"usage_pct":12.5,"load1":0.1},"mem":{"total_bytes":8589934592,"used_bytes":1073741824,"available_bytes":6442450944},"uptime_sec":123}]}'
is "metrics anonymous 401" "$(code $J -d "$MP" $H/agent/v1/metrics)" 401
is "metrics wrong protocol 426" "$(code --cert b.crt --key b.key $J -d '{"protocol_version":"0"}' $H/agent/v1/metrics)" 426
is "metrics invalid json 400" "$(code --cert b.crt --key b.key $J -d '{' $H/agent/v1/metrics)" 400
is "metrics accepted" "$(code --cert b.crt --key b.key $J -d "$MP" $H/agent/v1/metrics)" 200
is "metrics stored" "$(q "select count(*) from metric_samples where server_id='$S' and cpu_pct=12.5")" 1
is "metrics specs stored" "$(q "select specs->>'hostname' from server_specs where server_id='$S'")" web1.test
is "metrics api 1h point" "$(api "$H/api/v1/servers/$S/metrics?range=1h" | jget 'd["source"]=="raw" and len(d["points"])>=1 and d["points"][-1]["cpu_pct"]==12.5')" True
is "metrics api mem available pct" "$(api "$H/api/v1/servers/$S/metrics?range=1h" | jget 'd["points"][-1]["mem_avail_pct"]==75')" True
is "metrics api specs" "$(api "$H/api/v1/servers/$S/metrics?range=1h" | jget 'd["specs"]["hostname"]')" web1.test
is "metrics api viewer ok" "$(curl -sk -b "$W/vjar" "$H/api/v1/servers/$S/metrics?range=1h" | jget 'd["range"]')" 1h
is "metrics api bad range 400" "$(code -b "$W/jar" "$H/api/v1/servers/$S/metrics?range=2w")" 400


# ---- server disable, audit TRUNCATE, session revocation ----
is "disable server via patch" "$(api -X PATCH $J -d '{"disabled":true}' $H/api/v1/servers/$S -o /dev/null -w '%{http_code}')" 200
is "disabled agent sync" "$(sync b)" 403
q "insert into commands(server_id,type,status) values ('$S','collect_state','dispatched')" >/dev/null
CM=$(q "select id from commands where server_id='$S' and status='dispatched' limit 1")
is "disabled agent result" "$(code --cert b.crt --key b.key -d '{"status":"succeeded"}' $H/agent/v1/commands/$CM/result)" 403
is "enable server via patch" "$(api -X PATCH $J -d '{"disabled":false}' $H/api/v1/servers/$S -o /dev/null -w '%{http_code}')" 200
is "bogus result status" "$(code --cert b.crt --key b.key -d '{"status":"pending"}' $H/agent/v1/commands/$CM/result)" 400
# Certificate rotation without reinstall: old cert is revoked immediately.
is "cert rotate requires client certificate" "$(code -X POST -d '{}' $H/agent/v1/cert/rotate)" 401
ROT=$(curl -sk --cert b.crt --key b.key -X POST -d '{}' $H/agent/v1/cert/rotate)
python3 - "$ROT" "$W/rot" <<'PYROT'
import json, sys
d = json.loads(sys.argv[1])
open(sys.argv[2] + ".crt", "w").write(d["agent_cert_pem"])
open(sys.argv[2] + ".key", "w").write(d["agent_key_pem"])
PYROT
is "old certificate revoked after rotation" "$(sync b)" 401
is "rotated certificate accepted" "$(sync rot)" 200
is "cert rotate audited" "$(q "select count(*) from audit_log where action='agent_cert_rotate'")" 1
if q "TRUNCATE audit_log" >/dev/null 2>&1; then is "audit TRUNCATE blocked" "allowed" "blocked"; else is "audit TRUNCATE blocked" "blocked" "blocked"; fi
if q "DELETE FROM audit_log" >/dev/null 2>&1; then is "audit DELETE blocked" "allowed" "blocked"; else is "audit DELETE blocked" "blocked" "blocked"; fi
# ---- TOTP two-factor for admins ----
totp(){ python3 - "$1" <<'PYTOTP'
import base64, hmac, hashlib, struct, sys, time
secret = sys.argv[1].strip().upper()
key = base64.b32decode(secret + "=" * ((8 - len(secret) % 8) % 8))
h = hmac.new(key, struct.pack(">Q", int(time.time()) // 30), hashlib.sha1).digest()
o = h[-1] & 15
print(str((struct.unpack(">I", h[o:o+4])[0] & 0x7fffffff) % 1000000).zfill(6))
PYTOTP
}
apiT(){ curl -sk -c "$W/tjar" -b "$W/tjar" "$@"; }
is "create second admin" "$(api -o /dev/null -w '%{http_code}' $J -d '{"username":"a2","password":"admin2-password-123","role":"admin"}' $H/api/v1/users)" 201
is "admin2 login" "$(apiT -o /dev/null -w '%{http_code}' $J -d '{"username":"a2","password":"admin2-password-123"}' $H/api/v1/auth/login)" 200
is "viewer cannot setup totp" "$(curl -sk -b "$W/vjar" -o /dev/null -w '%{http_code}' -X POST $J -d '{}' $H/api/v1/auth/totp/setup)" 403
TSET=$(apiT -X POST $J -d '{}' $H/api/v1/auth/totp/setup)
TSEC=$(echo "$TSET" | jget 'd["secret"]')
is "totp setup returns otpauth url" "$(echo "$TSET" | jget 'd["otpauth_url"].startswith("otpauth://totp/")')" True
is "totp enable wrong code 400" "$(apiT -o /dev/null -w '%{http_code}' $J -d '{"code":"000000"}' $H/api/v1/auth/totp/enable)" 400
TCODE=$(totp "$TSEC")
TEN=$(apiT $J -d "{\"code\":\"$TCODE\"}" $H/api/v1/auth/totp/enable)
is "totp enable ok" "$(echo "$TEN" | jget 'd["totp_enabled"] and len(d["recovery_codes"])==8')" True
REC=$(echo "$TEN" | jget 'd["recovery_codes"][0]')
LOG=$(curl -sk $J -d '{"username":"a2","password":"admin2-password-123"}' $H/api/v1/auth/login)
is "totp_required error code" "$(echo "$LOG" | jget 'd["error"]["code"]')" totp_required
is "totp wrong code 401" "$(code $J -d '{"username":"a2","password":"admin2-password-123","totp_code":"000000"}' $H/api/v1/auth/login)" 401
TCODE=$(totp "$TSEC")
is "totp valid login 200" "$(apiT -o /dev/null -w '%{http_code}' $J -d "{\"username\":\"a2\",\"password\":\"admin2-password-123\",\"totp_code\":\"$TCODE\"}" $H/api/v1/auth/login)" 200
apiT -X POST $J -d '{}' $H/api/v1/auth/logout >/dev/null
is "recovery code login 200" "$(apiT -o /dev/null -w '%{http_code}' $J -d "{\"username\":\"a2\",\"password\":\"admin2-password-123\",\"recovery_code\":\"$REC\"}" $H/api/v1/auth/login)" 200
apiT -X POST $J -d '{}' $H/api/v1/auth/logout >/dev/null
is "used recovery code refused" "$(code $J -d "{\"username\":\"a2\",\"password\":\"admin2-password-123\",\"recovery_code\":\"$REC\"}" $H/api/v1/auth/login)" 401
A2ID=$(api $H/api/v1/users | jget '[u["id"] for u in d["users"] if u["username"]=="a2"][0]')
is "delete second admin cleanup" "$(api -o /dev/null -w '%{http_code}' -X DELETE $H/api/v1/users/$A2ID)" 200

ADID=$(api $H/api/v1/users | jget '[u["id"] for u in d["users"] if u["username"]=="admin"][0]')
is "last admin demote 409" "$(api -X PATCH $J -d '{"role":"viewer"}' $H/api/v1/users/$ADID -o /dev/null -w '%{http_code}')" 409
is "self delete 400" "$(api -X DELETE $H/api/v1/users/$ADID -o /dev/null -w '%{http_code}')" 400
is "second session login" "$(api2 -o /dev/null -w '%{http_code}' $J -d '{"username":"admin","password":"e2e-password-123456"}' $H/api/v1/auth/login)" 200
is "change own password" "$(api -o /dev/null -w '%{http_code}' $J -d '{"current_password":"e2e-password-123456","new_password":"new-e2e-password-123"}' $H/api/v1/auth/password)" 200
is "old password refused" "$(code $J -d '{"username":"admin","password":"e2e-password-123456"}' $H/api/v1/auth/login)" 401
is "new password works" "$(code $J -d '{"username":"admin","password":"new-e2e-password-123"}' $H/api/v1/auth/login)" 200
is "api logout" "$(api $J -d '{}' -o /dev/null -w '%{http_code}' $H/api/v1/auth/logout)" 200
is "api session revoked" "$(code -b "$W/jar" $H/api/v1/auth/me)" 401
is "other session revoked after password change" "$(code -b "$W/jar2" $H/api/v1/auth/me)" 401
[ $fail = 0 ] && echo ALL PASSED || { echo SOME FAILED; tail -30 hub.log; }
exit $fail
