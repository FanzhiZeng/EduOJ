#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/bin:$PATH"
state="${XDG_STATE_HOME:-$HOME/.local/state}/eduoj/m1"
secrets="$HOME/.config/eduoj/m1"
umask 077
mkdir -p "$state"
case "${1:-}" in
  apply|repeat)
    action=playbooks/site.yml
    args=(--vault-password-file "$secrets/vault.key" -e "@$secrets/credentials.yml") ;;
  verify) action=playbooks/verify-m1.yml; args=() ;;
  drill) action=playbooks/drill.yml; args=() ;;
  *) echo 'Usage: bash m1.sh {apply|repeat|verify|drill}' >&2; exit 2 ;;
esac
# Ansible reads the become password directly from the operator's terminal.
ANSIBLE_FORCE_COLOR=0 ansible-playbook -K "${args[@]}" "$action" | tee "$state/$1.log"
if [[ "$1" == repeat ]]; then
  if ! awk '/PLAY RECAP/{recap=1;next} recap && /changed=/{n++; if ($0 !~ /changed=0[[:space:]]/) bad=1} END{exit (n!=3 || bad)}' "$state/repeat.log"; then
    echo 'Idempotence check failed: inspect the second PLAY RECAP.' >&2
    exit 1
  fi
fi
