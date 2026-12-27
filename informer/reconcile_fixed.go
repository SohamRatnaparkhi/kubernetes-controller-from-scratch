//go:build fixed

package main

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
)

// reconcile gives each Pod a fixed name, so a stale read can't create an extra one.
func reconcile(ctx context.Context, client kubernetes.Interface, factory informers.SharedInformerFactory) error {
	lister := factory.Core().V1().Pods().Lister().Pods("default")
	for i := range want {
		name := fmt.Sprintf("demo-%d", i)
		if _, err := lister.Get(name); err == nil {
			continue // already in the informer's memory
		} else if !apierrors.IsNotFound(err) {
			return err
		}
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{"app": "demo"}},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Name: "pause", Image: "registry.k8s.io/pause:3.10",
			}}},
		}
		_, err := client.CoreV1().Pods("default").Create(ctx, pod, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			say("reconcile  %s already exists, the cache was behind", name)
		} else if err != nil {
			return err
		}
	}
	return nil
}
