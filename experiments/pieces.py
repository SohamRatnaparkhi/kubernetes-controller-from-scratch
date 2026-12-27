# Removes one piece of the PodSet controller at a time and records what breaks.
# Usage, from the repo root with the test cluster running: python3 experiments/pieces.py ["no Owns" ...]
# Stop your own copy of the controller first. This deletes every PodSet in the default namespace.
import os, shutil, signal, subprocess, sys, tempfile, time

ENV = {**os.environ, "KUBECONFIG": os.path.abspath("kind.kubeconfig")}
TIME = 'set.Status.CheckedAt = time.Now().Format(%s)\n\tset.Status.Ready = ready\n\treturn'
SAME = "if set.Status.Ready == ready {\n\t\treturn ctrl.Result{}, nil\n\t}\n\tset.Status.Ready = ready\n\treturn"


def checked_at(layout):
    return {
        "reconcile.go": [(SAME, TIME % layout), ('\t"fmt"\n', '\t"fmt"\n\t"time"\n')],
        "types.go": [('Ready int32 `json:"ready"`', 'Ready int32 `json:"ready"`\n\tCheckedAt string `json:"checkedAt"`')],
        "crd.yaml": [("ready: { type: integer, format: int32 }", "ready: { type: integer, format: int32 }\n                checkedAt: { type: string }")],
    }


VARIANTS = {
    "complete": {},
    "no Owns": {"main.go": [("Owns(&corev1.Pod{}). // and when a Pod that belongs to one changes\n", ""), ('\tcorev1 "k8s.io/api/core/v1"\n', "")]},
    "no owner reference": {"reconcile.go": [("if err := ctrl.SetControllerReference(set, pod, r.Scheme()); err != nil {\n\t\treturn err\n\t}\n", "")]},
    "no IgnoreNotFound": {"reconcile.go": [("return ctrl.Result{}, client.IgnoreNotFound(err) //", "return ctrl.Result{}, err //")]},
    "no check before writing status": {"reconcile.go": [(SAME, "set.Status.Ready = ready\n\treturn")]},
    "time in status": checked_at("time.RFC3339Nano"),
    "time in status, whole seconds": checked_at("time.RFC3339"),
}


def kubectl(*args):
    return subprocess.run(["kubectl", *args], capture_output=True, text=True, env=ENV, check=True).stdout


def pods():
    """Pods that exist and are not being deleted."""
    out = kubectl("get", "pods", "-l", "podset=demo", "-o", 'jsonpath={range .items[*]}{.metadata.name}={.metadata.deletionTimestamp}{"\\n"}{end}')
    return sum(line.endswith("=") for line in out.split())


def wait_for(count, limit):
    began = time.time()
    while time.time() - began < limit:
        if pods() == count:
            return f"{count} Pods after {time.time() - began:.1f}s"
        time.sleep(0.1)
    return f"still {pods()} Pods after {limit}s"


def ready():
    return kubectl("get", "podset", "demo", "-o", "jsonpath={.status.ready}") or "empty"


def build(name, edits):
    src = tempfile.mkdtemp(dir=".", prefix="variant-")
    for f in os.listdir("podset"):
        text = open(f"podset/{f}").read()
        for old, new in edits.get(f, []):
            assert text.count(old) == 1, (name, f, old)
            text = text.replace(old, new)
        open(f"{src}/{f}", "w").write(text)
    subprocess.run(["go", "build", "-o", f"{src}/controller", src], check=True)
    return src


def run(name, src):
    try:
        kubectl("apply", "-f", f"{src}/crd.yaml")
        kubectl("wait", "--for=condition=Established", "crd/podsets.demo.example.com")
        log = open(f"{src}/log", "w+")
        read = lambda: open(log.name).read()
        controller = subprocess.Popen([f"{src}/controller"], stdout=log, stderr=log, env=ENV)
        try:
            kubectl("apply", "-f", "podset/demo.yaml")
            created = wait_for(3, 10)
            deadline = time.time() + 6
            while ready() != "3" and time.time() < deadline:
                time.sleep(0.1)
            time.sleep(1)
            seen = ready()
            before = read().count("reconcile  ")
            time.sleep(5)
            idle = read().count("reconcile  ") - before
            kubectl("delete", "pod", "demo-1", "--grace-period=1", "--ignore-not-found")
            replaced = wait_for(3, 8)
            kubectl("delete", "podset", "demo")
            cleaned = wait_for(0, 8)
            errors = read().count("Reconciler error")
        finally:
            controller.send_signal(signal.SIGINT)
            controller.wait(10)
            kubectl("delete", "podset", "--all")
            kubectl("delete", "pods", "-l", "podset=demo", "--force", "--grace-period=0")
        print(f"{name}\n  create set:   {created}, status.ready {seen}\n  5s idle:      {idle} reconciles\n"
              f"  delete a Pod: {replaced}\n  delete set:   {cleaned}, {errors} errors logged", flush=True)
    finally:
        shutil.rmtree(src)


built = {name: build(name, edits) for name, edits in VARIANTS.items() if name in sys.argv[1:] or not sys.argv[1:]}
for name, src in built.items():
    run(name, src)
kubectl("apply", "-f", "podset/crd.yaml")
