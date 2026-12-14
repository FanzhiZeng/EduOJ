#!/usr/bin/env bash
# Run as the deployment operator, never as root. No secret travels via argv.
set -euo pipefail
cd "$(dirname "$0")"
if (( $# != 0 || EUID == 0 )) || [[ ! -t 0 || ! -t 1 ]]; then
  echo "请使用部署账号在交互终端执行 bash infra/ansible/reset-admin.sh，无需参数。" >&2
  exit 1
fi
export PATH="$HOME/.local/bin:$PATH"
repo=$(git rev-parse --show-toplevel)
state="$HOME/.config/eduoj/m2a"
binary="$repo/backend/bin/eduoj-admin-reset"
test -x "$binary" || { echo "请先构建 eduoj-admin-reset。" >&2; exit 1; }
umask 077
mkdir -p -- "$state"
# Require fresh validation, then explicitly invalidate this terminal's ticket.
/usr/bin/sudo -k -v
/usr/bin/sudo -k
exec 9>"$state/admin-delivery.lock"
flock -n 9 || { echo "另一个管理员凭据操作正在进行。" >&2; exit 1; }
EDUOJ_BOOTSTRAP_DIR="$state" python3 - "$binary" <<'PY'
import json
import os
from pathlib import Path
import subprocess
import sys
from urllib.parse import quote

root = Path.home()/".config/eduoj/m1"
raw = subprocess.check_output(["ansible-vault","view","--vault-password-file",
                               str(root/"vault.key"),str(root/"credentials.yml")])
password = quote(json.loads(raw)["eduoj_pg_password"], safe="")
os.environ["EDUOJ_DATABASE_URL"] = f"postgres://eduoj:{password}@127.0.0.1:5432/eduoj?sslmode=disable"
os.execv(sys.argv[1],[sys.argv[1]])
PY
