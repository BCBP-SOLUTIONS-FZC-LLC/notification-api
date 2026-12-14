package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// Shutdown budget (LLD §13). The chart sets terminationGracePeriodSeconds 60
// with a 10 s preStop sleep that runs before SIGTERM reaches the process, so
// everything below must finish within 50 s of SIGTERM:
//
//	readiness flips to 503 at once                          0 s
//	shutdownDrainDelay (default 2 s)                        ≤  5 s
//	API listener drain (in-flight requests)                 ≤ 25 s
//	pool (app) DrainAndClose                                ≤ 10 s (+1 s force-close grace)
//	Valkey client close                                     ~  0 s
//	metrics listener (served until here, final scrape)      ≤  2 s
//	tracer + logger flush (last: deferred in main)          ≤  5 s
//	worst case                                                43 s  (< 50 s)
//
// notification-api has no background workers or SQS consumers, so there is no
// workerStopTimeout. The API listener drain dominates.
const (
	shutdownDrainDelay  = 2 * time.Second
	httpDrainTimeout    = 25 * time.Second
	poolDrainTimeout    = 10 * time.Second
	poolForceCloseGrace = 1 * time.Second
	metricsDrainTimeout = 2 * time.Second
	requestTimeout      = 30 * time.Second
)

// lifecycle carries the probe state the HTTP router reads: draining once
// SIGTERM arrived (readiness 503), and nothing else — notification-api has no
// supervised background loops (those live in notification-router and
// notification-jobs).
type lifecycle struct {
	draining atomic.Bool
}

func newLifecycle() *lifecycle { return &lifecycle{} }

// drain makes /readyz fail so endpoints and the mesh stop routing new
// requests while the listener still serves in-flight ones.
func (l *lifecycle) drain() { l.draining.Store(true) }

// readiness returns a check that fails while the pod is draining.
func (l *lifecycle) readiness() check {
	return check{Name: "serving", Ping: func(context.Context) error {
		if l.draining.Load() {
			return errors.New("shutting down")
		}
		return nil
	}}
}

// liveness always returns healthy (no long-running background loops to watch).
func (l *lifecycle) liveness() check {
	return check{Name: "background_loops", Ping: func(context.Context) error { return nil }}
}

// check is a named probe used by the health endpoints.
type check struct {
	Name string
	Ping func(context.Context) error
}

// shutdownStep is one stage of the graceful drain.
type shutdownStep func(ctx context.Context)

// shutdownPlan sequences the drain after readiness is off.
type shutdownPlan struct {
	api     shutdownStep // HTTP API server drain
	pools   shutdownStep // pgcommon pool(s) DrainAndClose
	metrics shutdownStep // metrics listener drain (last: captures the final scrape)
}

// gracefulStop runs the drain sequence: readiness off, drain delay, API
// listener, pools, then metrics. The tracer and logger flush after it
// returns (main's deferred calls).
func gracefulStop(l *lifecycle, delay time.Duration, log gincommon.Logger, plan shutdownPlan) {
	l.drain()
	log.Info("shutdown: readiness off; draining", map[string]any{"drain_delay_ms": delay.Milliseconds()})
	if delay > 0 {
		time.Sleep(delay)
	}
	if plan.api != nil {
		ctx, cancel := context.WithTimeout(context.Background(), httpDrainTimeout)
		plan.api(ctx)
		cancel()
	}
	if plan.pools != nil {
		ctx, cancel := context.WithTimeout(context.Background(), poolDrainTimeout)
		plan.pools(ctx)
		cancel()
	}
	if plan.metrics != nil {
		ctx, cancel := context.WithTimeout(context.Background(), metricsDrainTimeout)
		plan.metrics(ctx)
		cancel()
	}
}

// poolCloser closes every pgcommon.Pool exactly once with DrainAndClose, in
// parallel and bounded: the graceful path calls close(), and the deferred
// call in run() on early return is a no-op after that.
type poolCloser struct {
	once  sync.Once
	log   gincommon.Logger
	names []string
	pools []*pgcommon.Pool
}

func newPoolCloser(log gincommon.Logger) *poolCloser {
	return &poolCloser{log: log}
}

// add registers a pool (nil-safe, deduplicates).
func (c *poolCloser) add(name string, p *pgcommon.Pool) {
	if p == nil {
		return
	}
	for _, q := range c.pools {
		if q == p {
			return
		}
	}
	c.names, c.pools = append(c.names, name), append(c.pools, p)
}

// close drains and closes every registered pool once, bounded by ctx.
func (c *poolCloser) close(ctx context.Context) {
	c.once.Do(func() {
		all := make(chan struct{})
		go func() {
			defer close(all)
			var wg sync.WaitGroup
			for i, p := range c.pools {
				wg.Go(func() {
					if err := p.DrainAndClose(ctx); err != nil {
						c.log.Error("pool drain", map[string]any{"pool": c.names[i], "error": err.Error()})
					}
				})
			}
			wg.Wait()
		}()
		var bound <-chan time.Time
		if dl, ok := ctx.Deadline(); ok {
			t := time.NewTimer(time.Until(dl) + poolForceCloseGrace)
			defer t.Stop()
			bound = t.C
		}
		select {
		case <-all:
		case <-bound:
			c.log.Error("pools did not close within the shutdown budget; exiting anyway", map[string]any{"pools": c.names})
		}
	})
}

// closeWithin is close with its own deadline (early-return deferred path).
func (c *poolCloser) closeWithin(d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	c.close(ctx)
}
