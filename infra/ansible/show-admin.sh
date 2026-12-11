#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/bin:$PATH"
repo=$(git rev-parse --show-toplevel)
state="$HOME/.config/eduoj/m2a"
umask 077
mkdir -p "$state"
exec 9>"$state/admin-delivery.lock"
flock 9
# The vault output is consumed in memory; the initial password is written only
# to /dev/tty by the bootstrap binary. This command is safe on repeat deploys.
EDUOJ_BOOTSTRAP_DIR="$state" python3 - "$repo/backend/bin/eduoj-admin-init" <<'PY'
import json
import os
from pathlib import Path
import subprocess
import sys
from urllib.parse import quote
secrets = Path.home()/".config/eduoj/m1"
raw = subprocess.check_output(["ansible-vault","view","--vault-password-file",str(secrets/"vault.key"),str(secrets/"credentials.yml")])
password = quote(json.loads(raw)["eduoj_pg_password"], safe="")
# This controller hosts the database in the lab. Other installations may
# supply a database URL to the same bootstrap binary directly.
os.environ["EDUOJ_DATABASE_URL"] = f"postgres://eduoj:{password}@127.0.0.1:5432/eduoj?sslmode=disable"
os.execv(sys.argv[1],[sys.argv[1]])
PY
