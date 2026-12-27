# Starts each controller version from zero Pods 20 times and counts the Pods it leaves.
# Usage, from the repo root: KUBECONFIG=kind.kubeconfig python3 experiments/trials.py bin/count bin/fixed
import collections, signal, subprocess, sys, tempfile, time

def pods():
    out = subprocess.run(["kubectl", "get", "pods", "-l", "app=demo", "-o", "name"], capture_output=True, text=True, check=True).stdout
    return len(out.split())

for binary in sys.argv[1:]:
    left, behind = collections.Counter(), 0
    for _ in range(20):
        subprocess.run(["kubectl", "delete", "pods", "-l", "app=demo", "--force", "--grace-period=0"], capture_output=True, check=True)
        while pods():
            time.sleep(0.1)
        with tempfile.NamedTemporaryFile("r") as log:
            p = subprocess.Popen([binary], stdout=open(log.name, "w"), stderr=subprocess.STDOUT)
            while "synced" not in open(log.name).read():
                time.sleep(0.02)
            time.sleep(0.7)
            p.send_signal(signal.SIGINT)
            p.wait()
            behind += "cache was behind" in open(log.name).read()
        left[pods()] += 1
    print(binary, "runs by Pods left:", dict(sorted(left.items())), "| runs that hit a stale read and recovered:", behind, flush=True)
