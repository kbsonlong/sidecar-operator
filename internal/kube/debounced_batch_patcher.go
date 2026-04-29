package kube

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"sidecar-operator/internal/metrics"
)

type BatchWorkloadPatcher interface {
	EnsureHostsAllowed(ctx context.Context, sourceNamespace, sourceWorkload string, hostEntries []string) (bool, error)
}

type DebouncedBatchPatcherConfig struct {
	FlushInterval time.Duration
	MaxBatch      int
	IdleEvict     time.Duration
}

type DebouncedBatchPatcher struct {
	inner   BatchWorkloadPatcher
	metrics *metrics.Metrics

	flushInterval time.Duration
	maxBatch      int
	idleEvict     time.Duration

	mu    sync.Mutex
	state map[sourceKey]*workloadQueue

	flushNow chan sourceKey
}

type sourceKey struct {
	Namespace string
	Workload  string
}

type workloadQueue struct {
	pending  map[string]struct{}
	lastSeen time.Time
}

func NewDebouncedBatchPatcher(inner BatchWorkloadPatcher, m *metrics.Metrics, cfg DebouncedBatchPatcherConfig) *DebouncedBatchPatcher {
	flushInterval := cfg.FlushInterval
	if flushInterval <= 0 {
		flushInterval = 5 * time.Second
	}
	maxBatch := cfg.MaxBatch
	if maxBatch <= 0 {
		maxBatch = 50
	}
	idleEvict := cfg.IdleEvict
	if idleEvict <= 0 {
		idleEvict = 10 * time.Minute
	}
	return &DebouncedBatchPatcher{
		inner:         inner,
		metrics:       m,
		flushInterval: flushInterval,
		maxBatch:      maxBatch,
		idleEvict:     idleEvict,
		state:         make(map[sourceKey]*workloadQueue),
		flushNow:      make(chan sourceKey, 1024),
	}
}

func (p *DebouncedBatchPatcher) EnsureHostAllowed(_ context.Context, sourceNamespace, sourceWorkload, hostEntry string) (bool, error) {
	if sourceNamespace == "" || sourceWorkload == "" {
		return false, errors.New("source namespace and workload are required")
	}
	if strings.TrimSpace(hostEntry) == "" {
		return false, errors.New("host is required")
	}
	if p.inner == nil {
		return false, errors.New("inner patcher not configured")
	}

	key := sourceKey{Namespace: sourceNamespace, Workload: sourceWorkload}
	now := time.Now()

	var size int
	p.mu.Lock()
	q, ok := p.state[key]
	if !ok {
		q = &workloadQueue{pending: make(map[string]struct{})}
		p.state[key] = q
	}
	q.lastSeen = now
	q.pending[hostEntry] = struct{}{}
	size = len(q.pending)
	p.mu.Unlock()

	if size >= p.maxBatch {
		select {
		case p.flushNow <- key:
		default:
		}
	}
	return false, nil
}

func (p *DebouncedBatchPatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(p.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case key := <-p.flushNow:
			p.flush(ctx, key, time.Now())
		case now := <-ticker.C:
			keys := p.snapshotKeys()
			for _, key := range keys {
				p.flush(ctx, key, now)
			}
		}
	}
}

func (p *DebouncedBatchPatcher) snapshotKeys() []sourceKey {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sourceKey, 0, len(p.state))
	for k := range p.state {
		out = append(out, k)
	}
	return out
}

func (p *DebouncedBatchPatcher) flush(ctx context.Context, key sourceKey, now time.Time) {
	hostEntries, idle := p.snapshotAndClear(key, now)
	if len(hostEntries) == 0 {
		if idle {
			p.evict(key)
		}
		return
	}

	_, err := p.inner.EnsureHostsAllowed(ctx, key.Namespace, key.Workload, hostEntries)
	if p.metrics != nil {
		if err != nil {
			p.metrics.AutoPatchFlushTotal.WithLabelValues("error").Inc()
		} else {
			p.metrics.AutoPatchFlushTotal.WithLabelValues("success").Inc()
		}
	}
	if err == nil {
		return
	}

	p.mu.Lock()
	q, ok := p.state[key]
	if !ok {
		q = &workloadQueue{pending: make(map[string]struct{})}
		p.state[key] = q
	}
	for _, he := range hostEntries {
		q.pending[he] = struct{}{}
	}
	q.lastSeen = now
	p.mu.Unlock()
}

func (p *DebouncedBatchPatcher) snapshotAndClear(key sourceKey, now time.Time) ([]string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	q, ok := p.state[key]
	if !ok {
		return nil, false
	}
	if len(q.pending) == 0 {
		return nil, now.Sub(q.lastSeen) > p.idleEvict
	}

	out := make([]string, 0, len(q.pending))
	for he := range q.pending {
		out = append(out, he)
	}
	q.pending = make(map[string]struct{})
	q.lastSeen = now
	sort.Strings(out)
	return out, false
}

func (p *DebouncedBatchPatcher) evict(key sourceKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	q, ok := p.state[key]
	if !ok {
		return
	}
	if len(q.pending) != 0 {
		return
	}
	delete(p.state, key)
}
