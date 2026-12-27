package main

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// PodSet is the Go version of the object defined in crd.yaml.
type PodSet struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PodSetSpec   `json:"spec"`
	Status PodSetStatus `json:"status,omitempty"`
}

// PodSetSpec is what you want. You write it.
type PodSetSpec struct {
	Replicas int32  `json:"replicas"`
	Image    string `json:"image"`
}

// PodSetStatus is what exists. The controller writes it.
type PodSetStatus struct {
	Ready int32 `json:"ready"`
}

type PodSetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []PodSet `json:"items"`
}

// Every Kubernetes type needs a deep copy method. Real projects generate these with controller-gen.

func (p *PodSet) DeepCopyObject() runtime.Object {
	out := *p // Spec and Status hold only plain values, so this copies them
	p.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	return &out
}

func (l *PodSetList) DeepCopyObject() runtime.Object {
	out := *l
	l.ListMeta.DeepCopyInto(&out.ListMeta)
	out.Items = make([]PodSet, len(l.Items))
	for i := range l.Items {
		out.Items[i] = *l.Items[i].DeepCopyObject().(*PodSet)
	}
	return &out
}
