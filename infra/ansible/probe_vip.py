"""Run on the Windows host: py infra/ansible/probe_vip.py [--baseline-only]."""
import argparse
from collections import Counter
import http.client
import json
from pathlib import Path
import subprocess
import threading
import time

VIP = "192.168.3.210"
NODES = {"vm2", "vm3"}
SSH = ["ssh", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
       "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=2"]


def probe():
    start = time.time()
    client = http.client.HTTPConnection(VIP, timeout=1)
    row = {"start": start, "status": None, "node": None}
    try:
        client.request("GET", "/healthz", headers={"Connection": "close"})
        response = client.getresponse()
        row["status"] = response.status
        row["node"] = response.getheader("X-EduOJ-Node")
        payload = json.loads(response.read())
        row["ok"] = (response.status == 200 and row["node"] in NODES
                     and payload.get("data", {}).get("node") == row["node"])
    except (OSError, http.client.HTTPException, ValueError, AttributeError) as error:
        row.update(ok=False, error=str(error))
    finally:
        client.close()
    row["end"] = time.time()
    return row


def clock_offset():
    # Use one SSH session and retain the smallest request/response uncertainty.
    with subprocess.Popen(SSH + ["vm1", "while read sample; do date +%s.%N; done"],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as proc:
        candidates = []
        try:
            for _ in range(6):
                start = time.time()
                proc.stdin.write("now\n")
                proc.stdin.flush()
                stamp = float(proc.stdout.readline())
                end = time.time()
                candidates.append(((end - start) / 2, stamp - (start + end) / 2))
        finally:
            proc.stdin.close()
        return min(candidates)


def capture(stop, rows):
    while not stop.is_set():
        rows.append(probe())
        stop.wait(0.10)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline-only", action="store_true")
    parser.add_argument("--accept", action="store_true", help="also run the idempotence and service checks before the fault drill")
    args = parser.parse_args()
    baseline = [probe() for _ in range(12)]
    hits = Counter(r["node"] for r in baseline if r["ok"])
    print("Baseline (12 independent TCP connections):", dict(hits), flush=True)
    if sum(hits.values()) != 12 or set(hits) != NODES:
        raise SystemExit("VIP baseline failed; restore both nodes before the drill.")
    if args.baseline_only:
        return

    uncertainty, offset = clock_offset()
    stop, rows = threading.Event(), []
    sampler = threading.Thread(target=capture, args=(stop, rows), daemon=True)
    sampler.start()
    try:
        action = "accept" if args.accept else "drill"
        subprocess.run(SSH + ["-t", "vm1", f"cd ~/project/EduOJ/infra/ansible && bash m1.sh {action}"], check=True)
        tail = [probe() for _ in range(12)]
    finally:
        stop.set()
        sampler.join()
    evidence = json.loads(subprocess.check_output(
        SSH + ["vm1", "cat ~/.local/state/eduoj/m1/drill.json"], text=True))
    final_error, final_offset = clock_offset()
    margin = max(uncertainty, final_error + abs(final_offset - offset))
    # Convert client epochs to the Director's clock, excluding ambiguous boundary requests.
    def interval(begin, end):
        return [r for r in rows if r["start"] + offset >= begin and r["end"] + offset < end]

    detection = [r for r in rows if evidence["first_down"] <= r["start"] + offset < evidence["removed"]]
    stable = interval(evidence["removed"] + margin, evidence["last_down"] - margin)
    recovery = Counter(r["node"] for r in tail if r["ok"])
    summary = {
        "director": evidence, "clock_uncertainty_ms": round(margin * 1000, 1),
        "baseline": dict(hits), "detection_requests": len(detection),
        "detection_failures": sum(not r["ok"] for r in detection),
        "while_removed_requests": len(stable),
        "while_removed_failures": sum(not r["ok"] or r["node"] != "vm3" for r in stable),
        "recovery": dict(recovery),
    }
    summary["pass"] = bool(evidence["removal_upper_ms"] <= 5000 and stable
                           and not summary["while_removed_failures"]
                           and set(recovery) == NODES and sum(recovery.values()) == 12)
    out = Path(__file__).resolve().parents[2] / ".artifacts" / "m1"
    out.mkdir(parents=True, exist_ok=True)
    report = out / time.strftime("vip-%Y%m%d-%H%M%S.json")
    report.write_text(json.dumps({"summary": summary, "samples": rows,
                                 "baseline": baseline, "recovery": tail}, indent=2), encoding="utf-8")
    print(json.dumps(summary, indent=2))
    print(report)
    if not summary["pass"]:
        raise SystemExit("M1 drill did not meet all acceptance targets.")


if __name__ == "__main__":
    main()
