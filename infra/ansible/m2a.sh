#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
repo=$(git rev-parse --show-toplevel)
export PATH="$HOME/.local/share/eduoj/toolchains/go1.27.5/bin:$HOME/.local/bin:$PATH"
umask 077
secrets="$HOME/.config/eduoj/m2a"
state="$HOME/.local/state/eduoj/m2a"
mkdir -p "$secrets" "$state"
# Generate once under a lock, then publish each complete token atomically.
(
  flock 9
  for node in vm2 vm3 jwt; do
    if [[ ! -s "$secrets/$node.token" ]]; then
      openssl rand -hex 32 > "$secrets/$node.tmp"
      mv "$secrets/$node.tmp" "$secrets/$node.token"
    fi
  done
  if [[ ! -s "$secrets/teacher.password" ]]; then
    openssl rand -hex 20 > "$secrets/teacher.tmp"
    mv "$secrets/teacher.tmp" "$secrets/teacher.password"
  fi
) 9>"$secrets/init.lock"
sandbox="$HOME/.local/share/eduoj/toolchains/go-judge-1.14.2/go-judge"
mkdir -p "$(dirname "$sandbox")"
if [[ ! -f "$sandbox" ]]; then
  transfer=$(mktemp "$(dirname "$sandbox")/download.XXXXXX")
  trap 'rm -f -- "$transfer"' EXIT
  curl -fsSL --retry 2 -o "$transfer" https://github.com/criyle/go-judge/releases/download/v1.14.2/go-judge_1.14.2_linux_amd64
  echo "0f38f7a09a4c583585852f54ebdf08b6b852fdc659fed104363d1151ce1f95a8  $transfer" | sha256sum --check --status
  chmod 755 "$transfer"
  mv "$transfer" "$sandbox"
fi
( cd "$repo/backend"
  for target in worker migrate demo api admin-init admin-reset; do
    go build -trimpath -o "bin/eduoj-$target" "./cmd/$target"
  done
)
plays=(playbooks/m2a.yml)
if [[ "${1:-}" == web ]]; then
  vip=$(ansible-inventory --host vm1 | python3 -c 'import json,sys;print(json.load(sys.stdin)["eduoj_vip"])')
  bash prepare-lab-tls.sh "$vip"
  export PATH="$HOME/.local/share/eduoj/toolchains/node-v24.24.0-linux-x64/bin:$PATH"
  (cd "$repo/frontend"; npm ci --no-audit --no-fund; npm run build)
  plays+=(playbooks/m2a-web.yml)
fi
ansible-playbook --syntax-check "${plays[@]}"
ANSIBLE_FORCE_COLOR=0 ansible-playbook -K --vault-password-file "$HOME/.config/eduoj/m1/vault.key" -e "@$HOME/.config/eduoj/m1/credentials.yml" "${plays[@]}" | tee "$state/apply.log"

if [[ "${1:-}" == web ]]; then bash show-admin.sh; fi
