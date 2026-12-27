# Kubernetes controller from scratch

Small Go programs that show how a Kubernetes controller works, one step at a time. They go with two posts on [my blog](https://www.sohamratnaparkhi.com/blog/): one builds a controller, the other looks inside its informer.

These are for learning. They leave out things a production controller needs, such as tests, leader election and metrics.

| Folder | What it does |
| --- | --- |
| [`bash/`](bash/controller.sh) | Keeps 3 Pods running with a Bash loop |
| [`polling/`](polling/main.go) | The same loop in Go, asking for all Pods every 5 seconds |
| [`podset/`](podset) | A small copy of ReplicaSet: a custom resource, a controller built with controller-runtime, and the files to run it in a cluster |
| [`tiny-informer/`](tiny-informer/main.go) | The idea of an informer in one loop |
| [`informer/`](informer) | Keeps 3 Pods running with a client-go informer. One version sometimes makes 4 Pods, the other fixes it. |
| [`experiments/`](experiments) | The programs behind the numbers in the posts |

## Set up a test cluster

You need Docker, Go 1.26 or later, and kubectl. Run everything from the root of this repository:

```bash
go run sigs.k8s.io/kind@v0.33.0 create cluster --name controllers \
  --image kindest/node:v1.37.0 --kubeconfig ./kind.kubeconfig
export KUBECONFIG=$PWD/kind.kubeconfig
```

The cluster gets its own kubeconfig file. In every new terminal, go to this folder and run the `export` line first. Without it, `kubectl` talks to the cluster you normally use.

## Run the programs

Stop one program and delete its Pods before you start the next.

```bash
./bash/controller.sh
go run ./polling
go run ./tiny-informer
go run ./informer               # sometimes makes 4 Pods
go run -tags fixed ./informer   # always 3
kubectl delete pods -l app=demo
```

The PodSet controller on your machine:

```bash
kubectl apply -f podset/crd.yaml
kubectl apply -f podset/demo.yaml
go run ./podset
```

The PodSet controller inside the cluster:

```bash
docker build -t podset-controller:dev -f podset/Dockerfile .
go run sigs.k8s.io/kind@v0.33.0 load docker-image podset-controller:dev --name controllers
kubectl apply -f podset/crd.yaml -f podset/deploy.yaml
```

## Run the experiments

```bash
python3 experiments/pieces.py               # removes one piece of the PodSet controller at a time. Deletes your PodSets.
go run ./experiments/measure traffic        # polling against an informer, 60 seconds
go run ./experiments/measure lag            # how far the informer's memory is behind
go run ./experiments/measure cut 20s        # what happens when the connection drops

go build -o bin/count ./informer
go build -tags fixed -o bin/fixed ./informer
python3 experiments/trials.py bin/count bin/fixed   # 20 runs of each, counting the Pods left
```

## Clean up

```bash
go run sigs.k8s.io/kind@v0.33.0 delete cluster --name controllers --kubeconfig ./kind.kubeconfig
```
