#!/usr/bin/env bash
# Keeps three Pods running: demo-0, demo-1 and demo-2.
export KUBECONFIG=kind.kubeconfig # only ever touch the test cluster

while true; do
  for name in demo-0 demo-1 demo-2; do
    if ! kubectl get pod "$name" >/dev/null 2>&1; then
      echo "$(date +%T)  $name is missing, creating it"
      kubectl run "$name" --image=registry.k8s.io/pause:3.10 --labels=app=demo >/dev/null
    fi
  done
  sleep 5
done
