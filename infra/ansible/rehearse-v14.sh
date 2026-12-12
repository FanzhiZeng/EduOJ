#!/usr/bin/env bash
# Use a trusted PostgreSQL 010 archive on vm1. Restore only in a disposable
# PostgreSQL cluster with a private Unix socket and no network listener.
set -euo pipefail
umask 077
export PATH="$HOME/.local/bin:$HOME/.local/share/eduoj/toolchains/go1.27.5/bin:/usr/lib/postgresql/14/bin:$PATH"
if [[ $# != 1 || ! -f "$1" || ! -r "$1" ]]; then
  echo "Usage: bash infra/ansible/rehearse-v14.sh /path/to/trusted-010.dump" >&2
  exit 2
fi
archive=$(realpath -- "$1")
cd "$(git rev-parse --show-toplevel)"
unset PGSERVICE PGSERVICEFILE PGHOSTADDR PGOPTIONS PGPORT PGDATABASE PGUSER PGHOST PGPASSWORD EDUOJ_DATABASE_URL
lab=$(mktemp -d /tmp/eduoj-v14.XXXXXXXX)
cleanup() {
  if [[ -f "$lab/pg/postmaster.pid" ]]; then
    pg_ctl -D "$lab/pg" -m fast -w stop >/dev/null || return 1
  fi
  rm -rf -- "$lab"
}
trap cleanup EXIT
(cd backend && go build -trimpath -o "$lab/migrate" ./cmd/migrate)
initdb -D "$lab/pg" -U lab_admin --no-locale --encoding=UTF8 --auth-local=trust --auth-host=reject >"$lab/init.log"
pg_ctl -D "$lab/pg" -o "-k $lab -c listen_addresses=''" -l "$lab/server.log" -w start >/dev/null
export PGHOST="$lab" PGUSER=eduoj PGDATABASE=eduoj_v14
createuser -U lab_admin --no-superuser --no-createdb --no-createrole eduoj
createdb -U lab_admin -O eduoj eduoj_v14
pg_restore -d eduoj_v14 --no-owner --no-privileges --single-transaction "$archive"
export EDUOJ_DATABASE_URL="postgresql:///eduoj_v14?host=$lab&user=eduoj"
query() { psql -X -v ON_ERROR_STOP=1 "$@"; }
[[ "$(query -Atc "SELECT count(*) FROM eduoj_migrations")" == 10 ]] || { echo "Expected schema 010"; exit 1; }
echo "PASS restored 010 snapshot in isolated database"
"$lab/migrate" --check
# Compare ordered records locally, retaining only a digest (never print data).
snapshot() {
  query -qAt <<'SQL' | sha256sum | cut -d' ' -f1
SELECT to_jsonb(m) FROM course_members m ORDER BY course_id,user_id;
SELECT to_jsonb(s)-'is_trial' FROM exercise_submissions s ORDER BY id;
SELECT to_jsonb(r) FROM submission_judge_runs r ORDER BY id;
SELECT to_jsonb(a) FROM courseware_assets a ORDER BY id;
SELECT to_jsonb(t) FROM oj_testcases t ORDER BY id;
SQL
}
before=$(snapshot)
"$lab/migrate"
"$lab/migrate"
[[ "$(snapshot)" == "$before" ]] || { echo "Historical data changed"; exit 1; }
"$lab/migrate" --check
[[ "$(query -Atc "SELECT count(*) FROM eduoj_migrations")" == 15 ]] || exit 1
echo "PASS 015 idempotence and historical membership, submission, verdict, asset and testcase parity"
query <<'SQL'
SELECT id,slug,visibility,enrollment_mode,learning_open FROM courses WHERE deleted_at IS NULL ORDER BY id;
SELECT count(*) AS submissions,count(*) FILTER(WHERE is_trial IS FALSE) AS formal,
 count(*) FILTER(WHERE is_trial IS TRUE) AS trials,count(*) FILTER(WHERE is_trial IS NULL) AS unresolved FROM exercise_submissions;
SELECT q.submission_id,s.course_id,s.exercise_id,s.user_id,s.language,s.current_run_id,q.reason
 FROM submission_upgrade_review q JOIN exercise_submissions s ON s.id=q.submission_id ORDER BY q.submission_id;
SQL
"$lab/migrate" --review
echo "PASS review has no unresolved decisions"
