package main

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type Reconciler struct{ client.Client }

// Reconcile makes the cluster match one PodSet. It is told which one, not what changed.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	// 1. What do you want?
	var set PodSet
	if err := r.Get(ctx, req.NamespacedName, &set); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err) // it was deleted, nothing to do
	}
	if set.DeletionTimestamp != nil {
		return ctrl.Result{}, nil // it is being deleted, don't create more Pods
	}

	// 2. What exists?
	var pods corev1.PodList
	if err := r.List(ctx, &pods, client.InNamespace(set.Namespace), client.MatchingLabels{"podset": set.Name}); err != nil {
		return ctrl.Result{}, err
	}
	have := map[string]corev1.Pod{}
	for _, pod := range pods.Items {
		if metav1.IsControlledBy(&pod, &set) {
			have[pod.Name] = pod
		}
	}
	say("reconcile  %s: want %d, have %d", set.Name, set.Spec.Replicas, len(have))

	// 3. Create what is missing.
	ready := int32(0)
	for i := range set.Spec.Replicas {
		name := fmt.Sprintf("%s-%d", set.Name, i)
		if pod, ok := have[name]; ok {
			if isReady(pod) {
				ready++
			}
			delete(have, name) // only from this map: what stays in it is extra
			continue
		}
		if err := r.createPod(ctx, &set, name); err != nil {
			return ctrl.Result{}, err
		}
	}

	// 4. Delete what is left over.
	for name, pod := range have {
		if pod.DeletionTimestamp != nil {
			continue // already on its way out
		}
		say("delete     %s", name)
		if err := r.Delete(ctx, &pod); client.IgnoreNotFound(err) != nil {
			return ctrl.Result{}, err
		}
	}

	// 5. Report what you saw.
	if set.Status.Ready == ready {
		return ctrl.Result{}, nil
	}
	set.Status.Ready = ready
	return ctrl.Result{}, r.Status().Update(ctx, &set)
}

func (r *Reconciler) createPod(ctx context.Context, set *PodSet, name string) error {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: set.Namespace, Labels: map[string]string{"podset": set.Name},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: set.Spec.Image}}},
	}
	if err := ctrl.SetControllerReference(set, pod, r.Scheme()); err != nil {
		return err
	}
	say("create     %s", name)
	err := r.Create(ctx, pod)
	if apierrors.IsAlreadyExists(err) {
		return nil // the copy in memory was behind
	}
	return err
}

func isReady(pod corev1.Pod) bool {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}
