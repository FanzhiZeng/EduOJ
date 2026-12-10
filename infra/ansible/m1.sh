#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/bin:$PATH"
state="${XDG_STATE_HOME:-$HOME/.local/state}/eduoj/m1"
secrets="$HOME/.config/eduoj/m1"
umask 077
mkdir -p "$state"
args=()
case "${1:-}" in
  apply|repeat|accept)
    plays=(playbooks/site.yml)
    args=(--vault-password-file "$secrets/vault.key" -e "@$secrets/credentials.yml")
    if [[ "$1" == accept ]]; then plays+=(playbooks/verify-m1.yml playbooks/drill.yml); fi ;;
  verify) plays=(playbooks/verify-m1.yml) ;;
  drill) plays=(playbooks/drill.yml) ;;
  *) echo 'Usage: bash m1.sh {apply|repeat|verify|drill|accept}' >&2; exit 2 ;;
esac
# -K reads directly from the terminal, once for all playbooks in this invocation.
ANSIBLE_FORCE_COLOR=0 ansible-playbook -K "${args[@]}" "${plays[@]}" | tee "$state/$1.log"
if [[ "$1" == repeat || "$1" == accept ]]; then
  # Only the first recap belongs to site.yml. The fault drill deliberately changes Nginx.
  if ! awk '
    /PLAY RECAP/ { if (recap) exit; recap=1; next }
    recap && /^PLAY / { exit }
    recap && /changed=/ { n++; if ($0 !~ /changed=0[[:space:]]/) bad=1 }
    END { exit (n != 3 || bad) }
  ' "$state/$1.log"; then
    echo 'Idempotence check failed: inspect the first PLAY RECAP.' >&2
    exit 1
  fi
fi
