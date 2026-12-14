#!/usr/bin/env bash
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd)
export PATH="$HOME/.local/share/eduoj/toolchains/go1.27.5/bin:$HOME/.local/bin:/usr/lib/postgresql/14/bin:$PATH"
umask 077
lab=$(mktemp -d /tmp/eduoj-m2a.XXXXXXXX)
tunnels=()
cleanup() {
  for pid in "${tunnels[@]}"; do
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  done
  pg_ctl -D "$lab/pg" -m fast -w stop >/dev/null 2>&1 || true
  if [[ -n "${redis_pid:-}" ]]; then
    kill "$redis_pid" 2>/dev/null || true
    wait "$redis_pid" 2>/dev/null || true
  fi
  rm -rf -- "$lab"
}
trap cleanup EXIT
initdb -D "$lab/pg" -U eduoj_test --encoding=UTF8 --no-locale --auth-local=trust --auth-host=reject >"$lab/init.log"
pg_ctl -D "$lab/pg" -o "-k $lab -c listen_addresses=''" -l "$lab/pg.log" -w start >/dev/null
createdb -h "$lab" -U eduoj_test eduoj_m2a_test
createdb -h "$lab" -U eduoj_test eduoj_m2a_http
createdb -h "$lab" -U eduoj_test eduoj_roles_test
createdb -h "$lab" -U eduoj_test eduoj_m2b_qa
createdb -h "$lab" -U eduoj_test eduoj_m3_qa
createdb -h "$lab" -U eduoj_test eduoj_choices_qa
createdb -h "$lab" -U eduoj_test eduoj_languages_qa
createdb -h "$lab" -U eduoj_test eduoj_rejudge
createdb -h "$lab" -U eduoj_test eduoj_rejudge_qa
createdb -h "$lab" -U eduoj_test eduoj_upgrade_test
createdb -h "$lab" -U eduoj_test eduoj_upgrade_qa
createdb -h "$lab" -U eduoj_test eduoj_batch2_qa
createdb -h "$lab" -U eduoj_test eduoj_batch3_qa
createdb -h "$lab" -U eduoj_test eduoj_batch4_qa
createdb -h "$lab" -U eduoj_test eduoj_batch5_qa
createdb -h "$lab" -U eduoj_test eduoj_enrollment
createdb -h "$lab" -U eduoj_test eduoj_admin_test
createdb -h "$lab" -U eduoj_test eduoj_m2a_takeover
redis-server --port 0 --unixsocket "$lab/redis.sock" --unixsocketperm 700 --save "" --appendonly no --dir "$lab" >"$lab/redis.log" 2>&1 &
redis_pid=$!
for ((i=0; i<50; i++)); do
  [[ -S "$lab/redis.sock" ]] && break
  sleep 0.1
done
nodes=()
case "${1:-}" in
  "") ;;
  vm2|vm3) nodes=("$1");;
  both) nodes=(vm2 vm3);;
  *) echo "Usage: bash test-m2a.sh [vm2|vm3|both]" >&2; exit 2;;
esac
for node in "${nodes[@]}"; do
  target=$(cd "$repo/infra/ansible" && ansible-inventory --host "$node" | python3 -c 'import json,sys; print(json.load(sys.stdin)["ansible_host"])')
  ssh -o BatchMode=yes -o ExitOnForwardFailure=yes -o ConnectTimeout=5 -N \
      -L "$lab/$node.sock:127.0.0.1:5050" "luo@$target" &
  tunnels+=("$!")
  for ((i=0; i<50; i++)); do
    [[ -S "$lab/$node.sock" ]] && break
    sleep 0.1
  done
done
if (( ${#nodes[@]} )); then
  ln -s "${nodes[0]}.sock" "$lab/judge.sock"
  export EDUOJ_TEST_JUDGE_TOKEN_FILE="$HOME/.config/eduoj/m2a/${nodes[0]}.token"
fi
if [[ "${1:-}" == both ]]; then export EDUOJ_TEST_BOTH_JUDGES=1; fi
cd "$repo/backend"
EDUOJ_TEST_SOCKET_DIR="$lab" go test -count=1 -v ./internal/teaching ./internal/classroomapi ./internal/judge ./internal/monitor
# Run both CLI modes on isolated databases. The upgrade fixture deliberately
# has unresolved records, while the freshly installed classroom has none.
go build -o "$lab/migrate" ./cmd/migrate
EDUOJ_DATABASE_URL="postgresql:///eduoj_upgrade_test?host=$lab&user=eduoj_test" "$lab/migrate" --check
if EDUOJ_DATABASE_URL="postgresql:///eduoj_upgrade_test?host=$lab&user=eduoj_test" "$lab/migrate" --review > "$lab/review.jsonl" 2>"$lab/review.log"; then
  echo "Expected the outstanding review list to stop cutover" >&2
  exit 1
fi
grep -q "6 unresolved upgrade decisions" "$lab/review.log"
EDUOJ_DATABASE_URL="postgresql:///eduoj_m2a_test?host=$lab&user=eduoj_test" "$lab/migrate" --review
echo "PASS: migration CLI gate and isolated review reports"
EDUOJ_TEST_SOCKET_DIR="$lab" python3 "$repo/infra/ansible/test-admin-delivery.py"
