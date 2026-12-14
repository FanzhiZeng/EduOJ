"""Exercise initial password delivery in a disposable PostgreSQL database and private PTY."""
import os
from pathlib import Path
import stat
import subprocess
import sys

lab = Path(os.environ["EDUOJ_TEST_SOCKET_DIR"])
state = lab / "bootstrap"
env = dict(os.environ, EDUOJ_BOOTSTRAP_DIR=str(state),
           EDUOJ_DATABASE_URL=f"postgresql:///eduoj_admin_test?user=eduoj_test&host={lab}")
subprocess.run(["go", "run", "./cmd/migrate"], check=True, env=env)
binary = lab / "admin-init"
subprocess.run(["go", "build", "-o", str(binary), "./cmd/admin-init"], check=True)
def detached():
    return subprocess.run([str(binary)], env=env, stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True, check=True)
first = detached()
pending = state / "admin.pending"
initial = pending.read_bytes()
assert len(initial) == 43 and stat.S_IMODE(pending.stat().st_mode) == 0o600
assert initial not in first.stdout + first.stderr
second = detached()
assert pending.read_bytes() == initial and initial not in second.stdout + second.stderr
# script(1) gives the child its own /dev/tty. Only this test captures its output.
receipt = subprocess.run(["script", "-q", "-e", "-c", str(binary), "/dev/null"], env=env,
                         input=b"\n", stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=True, timeout=10)
assert initial in receipt.stdout and b"eduoj_admin" in receipt.stdout and not pending.exists()
again = detached()
assert initial not in again.stdout + again.stderr and not pending.exists()
print("PASS: random admin credential delivered on PTY, absent from deployment output, no rotation on retry")

reset = lab / "admin-reset"
subprocess.run(["go","build","-o",str(reset),"./cmd/admin-reset"],check=True)
no_tty = subprocess.run([str(reset)],env=env,start_new_session=True,capture_output=True)
assert no_tty.returncode != 0
def recover(answer):
    return subprocess.run(["script","-q","-e","-c",str(reset),"/dev/null"],env=env,
                          input=answer,capture_output=True,check=True,timeout=12).stdout
pending.write_bytes(initial)
assert initial not in recover(b"cancel\n") and pending.exists()
import re
out = recover(b"eduoj_admin\n")
assert re.search(rb"[A-Za-z0-9_-]{32}",out) and initial not in out and not pending.exists()
assert not detached().stdout and not pending.exists()
print("PASS: controller recovery requires TTY, confirmation, rotates only on request")
