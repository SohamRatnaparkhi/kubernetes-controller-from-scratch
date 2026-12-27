// Measurements behind the post about informers. Run one mode at a time:
//
//	go run ./experiments/measure traffic   bytes and requests: polling every 5s vs an informer, 60s
//	go run ./experiments/measure lag       how far the informer's memory trails a write
//	go run ./experiments/measure cut 20s   cut the connection, delete a Pod, reconnect
//	go run ./experiments/measure cut 150s  same, but long enough for the API server to forget
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

var start = time.Now()

func say(format string, args ...any) {
	fmt.Printf("%7.2fs  %s\n", time.Since(start).Seconds(), fmt.Sprintf(format, args...))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// link is a client with its own TCP connections, which it counts and can cut.
type link struct {
	kubernetes.Interface
	bytes, requests atomic.Int64
	verbose         bool
	mu              sync.Mutex
	down            bool
	conns           []net.Conn
}

type countedConn struct {
	net.Conn
	n *atomic.Int64
}

func (c countedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.n.Add(int64(n))
	return n, err
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newLink() *link {
	l := &link{}
	config, err := clientcmd.BuildConfigFromFlags("", "kind.kubeconfig")
	must(err)
	config.QPS = -1
	config.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.down {
			return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
		}
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		l.conns = append(l.conns, c)
		return countedConn{c, &l.bytes}, nil
	}
	config.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return roundTripper(func(r *http.Request) (*http.Response, error) {
			l.requests.Add(1)
			res, err := next.RoundTrip(r)
			if l.verbose && err == nil {
				q := r.URL.Query()
				say("HTTP %d  watch=%s resourceVersion=%q sendInitialEvents=%s", res.StatusCode, q.Get("watch"), q.Get("resourceVersion"), q.Get("sendInitialEvents"))
			}
			return res, err
		})
	})
	l.Interface = kubernetes.NewForConfigOrDie(config)
	return l
}

func (l *link) setDown(down bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = down
	if down {
		for _, c := range l.conns {
			c.Close()
		}
		l.conns = nil
	}
}

// pod is never scheduled, so nothing but this program changes it.
func pod(name string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: corev1.PodSpec{SchedulerName: "nobody", Containers: []corev1.Container{{
			Name: "pause", Image: "registry.k8s.io/pause:3.10",
		}}},
	}
}

// namespace makes a fresh namespace holding n Pods.
func namespace(ctx context.Context, c kubernetes.Interface, prefix string, n int) string {
	ns, err := c.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: prefix + "-"}}, metav1.CreateOptions{})
	must(err)
	for {
		if _, err := c.CoreV1().ServiceAccounts(ns.Name).Get(ctx, "default", metav1.GetOptions{}); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			_, err := c.CoreV1().Pods(ns.Name).Create(ctx, pod(fmt.Sprintf("pod-%d", i)), metav1.CreateOptions{})
			must(err)
			<-slots
		}()
	}
	wg.Wait()
	return ns.Name
}

func informer(ctx context.Context, c kubernetes.Interface, ns string, h cache.ResourceEventHandler) informers.SharedInformerFactory {
	f := informers.NewSharedInformerFactoryWithOptions(c, 0, informers.WithNamespace(ns))
	i := f.Core().V1().Pods().Informer()
	if h != nil {
		_, err := i.AddEventHandler(h)
		must(err)
	}
	f.Start(ctx.Done())
	cache.WaitForCacheSync(ctx.Done(), i.HasSynced)
	return f
}

func touch(ctx context.Context, c kubernetes.Interface, ns, name string, n int) {
	patch := fmt.Sprintf(`{"metadata":{"annotations":{"n":"%d"}}}`, n)
	_, err := c.CoreV1().Pods(ns).Patch(ctx, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	must(err)
}

func traffic(ctx context.Context) {
	const n, runFor, every = 500, 60 * time.Second, 5 * time.Second
	admin, poller, watcher := newLink(), newLink(), newLink()
	ns := namespace(ctx, admin, "traffic", n)
	var events atomic.Int64
	count := func() { events.Add(1) }
	informer(ctx, watcher, ns, cache.ResourceEventHandlerFuncs{
		AddFunc: func(any) { count() }, UpdateFunc: func(_, _ any) { count() }, DeleteFunc: func(any) { count() }})
	say("informer start-up: %d request, %d bytes, %d events", watcher.requests.Load(), watcher.bytes.Load(), events.Load())
	r0, b0, e0 := watcher.requests.Load(), watcher.bytes.Load(), events.Load()
	changes := 0
	end := time.After(runFor)
	poll, change := time.NewTicker(every), time.NewTicker(6*time.Second)
	for {
		select {
		case <-poll.C:
			_, err := poller.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
			must(err)
		case <-change.C:
			changes++
			touch(ctx, admin, ns, fmt.Sprintf("pod-%d", changes), changes)
		case <-end:
			time.Sleep(time.Second)
			say("%d Pods, %d changes in %s", n, changes, runFor)
			say("polling:  %d requests, %d bytes", poller.requests.Load(), poller.bytes.Load())
			say("informer: %d requests, %d bytes, %d events", watcher.requests.Load()-r0, watcher.bytes.Load()-b0, events.Load()-e0)
			return
		}
	}
}

func lag(ctx context.Context) {
	const n = 500
	c, w := newLink(), newLink()
	ns := namespace(ctx, c, "lag", 0)
	f := informer(ctx, w, ns, nil)
	lister := f.Core().V1().Pods().Lister().Pods(ns)
	var lags, apiReads, memReads []time.Duration
	missed := 0
	for i := range n {
		name := fmt.Sprintf("pod-%d", i)
		_, err := c.CoreV1().Pods(ns).Create(ctx, pod(name), metav1.CreateOptions{})
		must(err)
		returned := time.Now()
		if _, err := lister.Get(name); apierrors.IsNotFound(err) {
			missed++
			for apierrors.IsNotFound(err) {
				time.Sleep(20 * time.Microsecond)
				_, err = lister.Get(name)
			}
			lags = append(lags, time.Since(returned))
		}
		t := time.Now()
		_, err = c.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
		must(err)
		apiReads = append(apiReads, time.Since(t))
		t = time.Now()
		for range 1000 {
			lister.Get(name)
		}
		memReads = append(memReads, time.Since(t)/1000)
	}
	say("%d creates: %d were missing from memory right after Create returned", n, missed)
	report("lag when missing", lags)
	report("GET from the API server", apiReads)
	report("Get from informer memory", memReads)
}

func report(what string, d []time.Duration) {
	if len(d) == 0 {
		return
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	say("%-26s p50 %-12v p99 %-12v max %v", what, d[len(d)/2], d[len(d)*99/100], d[len(d)-1])
}

func cut(ctx context.Context, outage time.Duration) {
	admin, l := newLink(), newLink()
	ns := namespace(ctx, admin, "cut", 3)
	l.verbose = true
	back := make(chan struct{})
	f := informer(ctx, l, ns, cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) { say("event    added   %s", obj.(*corev1.Pod).Name) },
		DeleteFunc: func(obj any) {
			if t, ok := obj.(cache.DeletedFinalStateUnknown); ok {
				say("event    deleted %s, as DeletedFinalStateUnknown", t.Key)
			} else {
				say("event    deleted %s, as %T", obj.(*corev1.Pod).Name, obj)
			}
			close(back)
		},
	})
	size := func() int { return len(f.Core().V1().Pods().Informer().GetStore().ListKeys()) }
	say("synced, %d Pods in memory", size())

	time.Sleep(3 * time.Second) // let the watch settle, like one that has been open a while
	l.setDown(true)
	cutAt := time.Now()
	say("---- connection cut")
	zero := int64(0)
	must(admin.CoreV1().Pods(ns).Delete(ctx, "pod-1", metav1.DeleteOptions{GracePeriodSeconds: &zero}))
	say("pod-1 deleted in the cluster, %d Pods in memory", size())
	n := 0
	for time.Since(cutAt) < outage { // other changes keep happening in the cluster
		n++
		touch(ctx, admin, ns, "pod-0", n)
		time.Sleep(100 * time.Millisecond)
	}
	l.setDown(false)
	say("---- connection back after %s and %d other changes", outage, n)
	select {
	case <-back:
	case <-time.After(75 * time.Second):
		say("gave up waiting")
	}
	say("%d Pods in memory", size())
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	switch os.Args[1] {
	case "traffic":
		traffic(ctx)
	case "lag":
		lag(ctx)
	case "cut":
		d, err := time.ParseDuration(os.Args[2])
		must(err)
		cut(ctx, d)
	}
}
