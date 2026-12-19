#!/bin/sh
# Bootstraps a disposable container cluster. Used in two places:
#   - locally, once, when the Docker postgres volume is first initialised. This
#     is AP-6 (option A): do not start the postgres service until approved;
#   - in CI (backend-ci.yml, job migrations), against the job's own throwaway
#     postgres service container, with secrets generated for that run.
#
# 1. Applies the same reviewed bootstrap as every other environment.
# 2. Local containers only: sets disposable role secrets from deploy/local/.env
#    (other environments set them interactively; Readiness §8.3).
set -eu
psql -X -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
  -v marker="$SBS_DATABASE_MARKER" -f /sbs-bootstrap/bootstrap.sql

psql -X -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
  -v migrator_secret="$SBS_LOCAL_MIGRATOR_PASSWORD" \
  -v app_secret="$SBS_LOCAL_APP_PASSWORD" \
  -v readonly_secret="$SBS_LOCAL_READONLY_PASSWORD" <<'SQL'
ALTER ROLE sbs_migrator PASSWORD :'migrator_secret';
ALTER ROLE sbs_app PASSWORD :'app_secret';
ALTER ROLE sbs_readonly PASSWORD :'readonly_secret';
SQL
