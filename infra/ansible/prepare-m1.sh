#!/usr/bin/env bash
# Run on vm1 as luo. Build the deployment inputs and initialize the encrypted data-service secrets.
set -euo pipefail
cd "$(dirname "$0")"
repo=$(git rev-parse --show-toplevel)
export PATH="$HOME/.local/share/eduoj/toolchains/go1.27.5/bin:$HOME/.local/share/eduoj/toolchains/node-v24.24.0-linux-x64/bin:$HOME/.local/bin:$PATH"
( cd "$repo/backend"; CGO_ENABLED=0 go build -trimpath -o bin/eduoj-api ./cmd/api )
( cd "$repo/frontend"; npm ci --no-audit --no-fund; npm run build )
dir="$HOME/.config/eduoj/m1"
umask 077
mkdir -p "$dir"
chmod 700 "$dir"
exec 9>"$dir/init.lock"
flock 9
if [[ ! -s "$dir/credentials.yml" ]]; then
  if [[ ! -s "$dir/vault.key" ]]; then openssl rand -hex 32 > "$dir/vault.key"; fi
  tmp=$(mktemp -d "$dir/init.XXXXXX")
  trap 'rm -rf -- "$tmp"' EXIT
  python3 -c 'import json,secrets; print(json.dumps({key:secrets.token_hex(32) for key in ("eduoj_pg_password","eduoj_redis_password")}))' |
    ansible-vault encrypt --vault-password-file "$dir/vault.key" --output "$tmp/credentials.yml" -
  mv "$tmp/credentials.yml" "$dir/credentials.yml"
fi
ansible-vault view --vault-password-file "$dir/vault.key" "$dir/credentials.yml" >/dev/null
ansible-playbook --syntax-check playbooks/site.yml
ansible-playbook --syntax-check playbooks/verify-m1.yml
ansible-playbook --syntax-check playbooks/drill.yml
