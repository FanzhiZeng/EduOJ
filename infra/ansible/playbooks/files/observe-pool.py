"""Measure one outage on the director's clock. Print JSON for the Windows probe."""
import json
import socket
import subprocess
import sys
import time

vip, backend = sys.argv[1:3]
deadline = time.monotonic() + 110
initial_ok = down = removed = restored = None
last_ok_tick = None
while time.monotonic() < deadline:
    try:
        with socket.create_connection((backend, 80), timeout=0.25):
            healthy = True
    except OSError:
        healthy = False
    pool = subprocess.check_output(["ipvsadm", "-Ln", "-t", vip + ":80"], text=True)
    member = any(line.split()[:2] == ["->", backend + ":80"] for line in pool.splitlines())
    now = time.time()
    tick = time.monotonic()
    if down is None:
        if healthy and member:
            initial_ok, last_ok_tick = now, tick
        elif initial_ok is not None and not healthy:
            down = now
    if down is not None and removed is None and not member:
        removed = now
        upper_ms = round((tick - last_ok_tick) * 1000, 1)
    if removed is not None and healthy and member:
        restored = now
        break
    time.sleep(0.05)
if restored is None:
    sys.exit("Did not observe baseline, stopped backend, removal and readmission in order")
print(json.dumps(dict(last_ok=initial_ok, first_down=down, removed=removed,
                      restored=restored, removal_upper_ms=upper_ms)))
