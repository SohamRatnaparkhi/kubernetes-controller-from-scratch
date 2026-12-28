// Keeps three Pods labelled app=demo running, using one informer.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/workqueue"
)

const want = 3

var start = time.Now()

func say(format string, args ...any) {
	fmt.Printf("%6.2fs  %s\n", time.Since(start).Seconds(), fmt.Sprintf(format, args...))
}

// logRequests prints every HTTP request that goes to the API server.
type logRequests struct{ next http.RoundTripper }

func (l logRequests) RoundTrip(r *http.Request) (*http.Response, error) {
	say("HTTP       %s %s", r.Method, r.URL.RequestURI())
	return l.next.RoundTrip(r)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	config, err := clientcmd.BuildConfigFromFlags("", "kind.kubeconfig")
	if err != nil {
		panic(err)
	}
	config.Wrap(func(next http.RoundTripper) http.RoundTripper { return logRequests{next} })
	client := kubernetes.NewForConfigOrDie(config)

	// The informer: one watch on Pods, narrowed to one namespace and label.
	// The 0 means: don't send me the same Pods again on a timer.
	factory := informers.NewSharedInformerFactoryWithOptions(client, 0,
		informers.WithNamespace("default"),
		informers.WithTweakListOptions(func(o *metav1.ListOptions) { o.LabelSelector = "app=demo" }))
	pods := factory.Core().V1().Pods()

	// Every event puts the same key, "demo", on the queue. What happened is only printed.
	queue := workqueue.NewTypedRateLimitingQueue(workqueue.DefaultTypedControllerRateLimiter[string]())
	event := func(kind string, obj any) {
		pod, _ := cache.DeletionHandlingMetaNamespaceKeyFunc(obj) // "namespace/name"
		say("event      %s %s", kind, pod)
		queue.Add("demo")
	}
	pods.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { event("added  ", obj) },
		UpdateFunc: func(_, obj any) { event("updated", obj) },
		DeleteFunc: func(obj any) { event("deleted", obj) },
	})

	factory.Start(ctx.Done())
	cache.WaitForCacheSync(ctx.Done(), pods.Informer().HasSynced) // wait until every existing Pod is loaded
	say("synced")

	queue.Add("demo")
	go func() { <-ctx.Done(); queue.ShutDown() }()
	for {
		key, shutdown := queue.Get()
		if shutdown {
			return
		}
		if err := reconcile(ctx, client, factory); err != nil {
			say("error      %v", err)
			queue.AddRateLimited(key)
		} else {
			queue.Forget(key)
		}
		queue.Done(key)
	}
}
