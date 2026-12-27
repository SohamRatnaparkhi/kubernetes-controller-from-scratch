// A small copy of ReplicaSet: keeps as many Pods running as each PodSet asks for.
package main

import (
	"fmt"
	"os"
	"time"

	"go.uber.org/zap/zapcore"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

var start = time.Now()

func say(format string, args ...any) {
	fmt.Printf("%6.2fs  %s\n", time.Since(start).Seconds(), fmt.Sprintf(format, args...))
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ctrl.SetLogger(zap.New(zap.Level(zapcore.ErrorLevel), zap.StacktraceLevel(zapcore.PanicLevel))) // errors only

	// Uses the file in $KUBECONFIG. Without one, uses the ServiceAccount of the Pod it runs in.
	config, err := clientcmd.BuildConfigFromFlags("", os.Getenv("KUBECONFIG"))
	if err != nil {
		return err
	}
	manager, err := ctrl.NewManager(config, ctrl.Options{
		Metrics: server.Options{BindAddress: "0"}, // no metrics server, so it needs no free port
	})
	if err != nil {
		return err
	}

	// Tell the client which Go type belongs to demo.example.com/v1 PodSet.
	group := schema.GroupVersion{Group: "demo.example.com", Version: "v1"}
	manager.GetScheme().AddKnownTypes(group, &PodSet{}, &PodSetList{})
	metav1.AddToGroupVersion(manager.GetScheme(), group)

	err = ctrl.NewControllerManagedBy(manager).
		For(&PodSet{}).      // run Reconcile when a PodSet changes
		Owns(&corev1.Pod{}). // and when a Pod that belongs to one changes
		Complete(&Reconciler{manager.GetClient()})
	if err != nil {
		return err
	}
	return manager.Start(ctrl.SetupSignalHandler())
}
