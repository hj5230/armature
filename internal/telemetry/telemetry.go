package telemetry

import (
	"context"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/hj5230/armature/internal/gateway"
	"github.com/hj5230/armature/internal/store"
)

const maxReservoir = 256

type methodKey struct {
	service   string
	procedure string
}

type methodBucket struct {
	requests   int64
	errors     int64
	bytes      int64
	durations  []float64
	lastCaller string
}

// Snapshot is an instant point-in-time view of gateway traffic & method latency.
type Snapshot struct {
	TotalRequests int64                 `json:"total_requests"`
	TotalErrors   int64                 `json:"total_errors"`
	TotalBytes    int64                 `json:"total_bytes"`
	Methods       []store.MethodSummary `json:"methods"`
	Callers       []CallerStat          `json:"callers"`
}

type CallerStat struct {
	Email    string `json:"email"`
	Requests int64  `json:"requests"`
	LastSeen string `json:"last_seen"`
}

// Collector implements gateway.Observer, aggregating per-RPC-method QPS, error
// rates, and latency percentiles in memory with periodic flushes to SQLite.
type Collector struct {
	st *store.Store

	mu      sync.Mutex
	pending map[methodKey]*methodBucket
	totals  map[methodKey]*methodBucket
	callers map[string]*CallerStat
}

// NewCollector returns a Collector backed by an optional store.Store.
func NewCollector(st *store.Store) *Collector {
	return &Collector{
		st:      st,
		pending: map[methodKey]*methodBucket{},
		totals:  map[methodKey]*methodBucket{},
		callers: map[string]*CallerStat{},
	}
}

// Record ingests a single completed RPC event from the gateway.
func (c *Collector) Record(ev gateway.RequestEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := methodKey{service: ev.Service, procedure: ev.Procedure}
	isErr := ev.Status >= 400

	for _, m := range []map[methodKey]*methodBucket{c.pending, c.totals} {
		b := m[key]
		if b == nil {
			b = &methodBucket{}
			m[key] = b
		}
		b.requests++
		if isErr {
			b.errors++
		}
		b.bytes += ev.Bytes
		if len(b.durations) < maxReservoir {
			b.durations = append(b.durations, ev.DurationMS)
		} else {
			b.durations[int(b.requests)%maxReservoir] = ev.DurationMS
		}
		if ev.UserEmail != "" {
			b.lastCaller = ev.UserEmail
		}
	}

	if ev.UserEmail != "" {
		cs := c.callers[ev.UserEmail]
		if cs == nil {
			cs = &CallerStat{Email: ev.UserEmail}
			c.callers[ev.UserEmail] = cs
		}
		cs.Requests++
		cs.LastSeen = time.Now().UTC().Format(time.RFC3339)
	}
}

// Snapshot returns live in-memory method-level APM stats.
func (c *Collector) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	var snap Snapshot
	for k, b := range c.totals {
		snap.TotalRequests += b.requests
		snap.TotalErrors += b.errors
		snap.TotalBytes += b.bytes
		snap.Methods = append(snap.Methods, store.MethodSummary{
			Service:   k.service,
			Procedure: k.procedure,
			Requests:  b.requests,
			Errors:    b.errors,
			Bytes:     b.bytes,
			P50MS:     percentile(b.durations, 0.50),
			P95MS:     percentile(b.durations, 0.95),
		})
	}
	sort.Slice(snap.Methods, func(i, j int) bool {
		return snap.Methods[i].Requests > snap.Methods[j].Requests
	})

	for _, cs := range c.callers {
		snap.Callers = append(snap.Callers, *cs)
	}
	sort.Slice(snap.Callers, func(i, j int) bool {
		return snap.Callers[i].Requests > snap.Callers[j].Requests
	})
	return snap
}

// Flush writes pending minute-bucketed method metrics to SQLite and clears the pending map.
func (c *Collector) Flush() error {
	if c.st == nil {
		return nil
	}
	c.mu.Lock()
	batch := c.pending
	c.pending = map[methodKey]*methodBucket{}
	c.mu.Unlock()

	if len(batch) == 0 {
		return nil
	}
	bucket := time.Now().UTC().Format("2006-01-02T15:04Z")
	for k, b := range batch {
		if err := c.st.UpsertMethodMetric(store.MethodMetricRow{
			Bucket:     bucket,
			Service:    k.service,
			Procedure:  k.procedure,
			Requests:   b.requests,
			Errors:     b.errors,
			Bytes:      b.bytes,
			P50MS:      percentile(b.durations, 0.50),
			P95MS:      percentile(b.durations, 0.95),
			LastCaller: b.lastCaller,
		}); err != nil {
			return err
		}
	}
	return nil
}

// StartBackground flushes method telemetry and samples host metrics on an interval until ctx cancels.
func (c *Collector) StartBackground(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		if c.st != nil {
			_ = c.st.InsertHostMetric(SampleHost())
		}
		tk := time.NewTicker(interval)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = c.Flush()
				return
			case <-tk.C:
				_ = c.Flush()
				if c.st != nil {
					_ = c.st.InsertHostMetric(SampleHost())
				}
			}
		}
	}()
}

func percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return math.Round(cp[idx]*10) / 10
}
