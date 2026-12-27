// The idea of an informer in one loop: watch, keep a copy, tell your code.
package main

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	config, err := clientcmd.BuildConfigFromFlags("", "kind.kubeconfig")
	if err != nil {
		panic(err)
	}
	client := kubernetes.NewForConfigOrDie(config)

	// One request that stays open. The API server sends the Pods that exist, then every change.
	stream, err := client.CoreV1().Pods("default").Watch(context.Background(), metav1.ListOptions{LabelSelector: "app=demo"})
	if err != nil {
		panic(err)
	}

	pods := map[string]*corev1.Pod{} // the copy in memory
	for event := range stream.ResultChan() {
		pod, ok := event.Object.(*corev1.Pod)
		if !ok {
			panic(fmt.Sprint("the watch failed: ", event.Object))
		}
		if event.Type == watch.Deleted {
			delete(pods, pod.Name)
		} else {
			pods[pod.Name] = pod
		}
		somethingChanged(event.Type, pod.Name, pods) // your code
	}
}

func somethingChanged(what watch.EventType, name string, pods map[string]*corev1.Pod) {
	fmt.Printf("%-8s  %s, %d Pods in memory\n", what, name, len(pods))
}
