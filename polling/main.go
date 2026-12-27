// Keeps three Pods running by asking the API server for all of them every 5 seconds.
package main

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const want = 3

func main() {
	config, err := clientcmd.BuildConfigFromFlags("", "kind.kubeconfig")
	if err != nil {
		panic(err)
	}
	client := kubernetes.NewForConfigOrDie(config)

	for {
		if err := reconcile(context.Background(), client); err != nil {
			fmt.Println("will try again:", err)
		}
		time.Sleep(5 * time.Second)
	}
}

func reconcile(ctx context.Context, client kubernetes.Interface) error {
	// 1. Look at what exists.
	pods, err := client.CoreV1().Pods("default").List(ctx, metav1.ListOptions{LabelSelector: "app=demo"})
	if err != nil {
		return err
	}
	// 2. Compare it with what you want.
	have := len(pods.Items)
	fmt.Printf("want %d, have %d\n", want, have)
	// 3. Act on the difference.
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
