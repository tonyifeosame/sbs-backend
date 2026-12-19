#!/usr/bin/env sh
# Static review of bootstrap.sql (Readiness §8.7 step 1). Offline: it reads the
# file and never connects to PostgreSQL. CI and reviewers run it before AP-6.
#   sh deploy/db/bootstrap/check.sh [path/to/bootstrap.sql]
set -eu
file="${1:-$(dirname "$0")/bootstrap.sql}"
fail=0
report() { echo "check: $1"; fail=1; }

# Strip -- comments (bootstrap.sql uses no block comments or dollar quotes).
code="$(sed 's/--.*$//' "$file")"

# 1. Only the SBS database may be named.
bad="$(echo "$code" | grep -oiE '(^|[^A-Za-z_])(DATABASE|\\connect)[[:space:]]+[A-Za-z_][A-Za-z0-9_]*' \
  | awk '{n=tolower($NF); if (n!="surebetslips" && n!="surebetslips_test") print n}')"
[ -n "$bad" ] && report "other database named: $(echo $bad)"

# 2. Only sbs_* roles may be created or altered.
bad="$(echo "$code" | grep -oiE '(CREATE|ALTER)[[:space:]]+ROLE[[:space:]]+[A-Za-z_][A-Za-z0-9_]*' \
  | awk '{n=tolower($NF); if (n!="sbs_migrator" && n!="sbs_app" && n!="sbs_readonly") print n}')"
[ -n "$bad" ] && report "non-SBS role: $(echo $bad)"

# 3. Forbidden statements (Readiness §8.1.3) and host configuration changes.
for pattern in 'DROP[[:space:]]' 'ALTER[[:space:]]+SYSTEM' 'REASSIGN[[:space:]]+OWNED' 'pg_reload_conf' \
               'COPY[^;]*PROGRAM' 'SUPERUSER[[:space:];]' 'CREATEROLE[[:space:];]' 'CREATEDB[[:space:];]' \
               'pg_hba' 'ALTER[[:space:]]+DATABASE[[:space:]]+[^s]' 'PASSWORD'; do
  if echo "$code" | grep -qiE "(^|[^A-Za-z_])$pattern"; then
    # NOSUPERUSER / NOCREATEROLE / NOCREATEDB are the required negations.
    hits="$(echo "$code" | grep -iE "(^|[^A-Za-z_])$pattern" | grep -viE "NO(SUPERUSER|CREATEROLE|CREATEDB)" || true)"
    [ -n "$hits" ] && report "forbidden pattern '$pattern': $hits"
  fi
done

[ "$fail" -eq 0 ] && echo "check: $file passes the static review" || exit 1
