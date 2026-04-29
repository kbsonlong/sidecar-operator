package kube

import (
	"context"
	"testing"
	"time"
)

type fakeBatchPatcher struct {
	calls int
	hosts []string
}

func (f *fakeBatchPatcher) EnsureHostsAllowed(_ context.Context, _, _ string, hostEntries []string) (bool, error) {
	f.calls++
	f.hosts = append([]string{}, hostEntries...)
	return true, nil
}

func TestDebouncedBatchPatcherFlush(t *testing.T) {
	t.Parallel()

	inner := &fakeBatchPatcher{}
	p := NewDebouncedBatchPatcher(inner, nil, DebouncedBatchPatcherConfig{
		FlushInterval: 5 * time.Millisecond,
		MaxBatch:      10,
		IdleEvict:     10 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)

	if _, err := p.EnsureHostAllowed(ctx, "team-a", "payments", "team-b/echo.team-b.svc.cluster.local"); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	time.Sleep(20 * time.Millisecond)
	if inner.calls == 0 {
		t.Fatal("expected flush to happen")
	}
}
