//go:build !fixed

package main

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
)

// reconcile isn't told what happened. It counts and fills the gap.
func reconcile(ctx context.Context, client kubernetes.Interface, factory informers.SharedInformerFactory) error {
	// This reads the informer's memory, not the API server.
	pods, err := factory.Core().V1().Pods().Lister().Pods("default").List(labels.Everything())
	if err != nil {
		return err
	}
	have := 0
	for _, pod := range pods {
		if pod.DeletionTimestamp == nil {
			have++
		}
	}
	say("reconcile  want %d, have %d", want, have)
	for ; have < want; have++ {
		pod := &corev1.Pod{
			// Kubernetes adds a random ending to GenerateName.
			ObjectMeta: metav1.ObjectMeta{GenerateName: "demo-", Labels: map[string]string{"app": "demo"}},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Name: "pause", Image: "registry.k8s.io/pause:3.10",
			}}},
		}
		if _, err := client.CoreV1().Pods("default").Create(ctx, pod, metav1.CreateOptions{}); err != nil {
			return err
		}
	}
	return nil
}
