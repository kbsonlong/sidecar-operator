package als

import (
	"context"
	"testing"
	"time"

	accesslogdatav3 "github.com/envoyproxy/go-control-plane/envoy/data/accesslog/v3"

	"sidecar-operator/internal/policy"
	"sidecar-operator/internal/store"
)

type fakePatcher struct {
	host string
}

func (f *fakePatcher) EnsureHostAllowed(_ context.Context, _, _, host string) (bool, error) {
	f.host = host
	return true, nil
}

func TestHandleHTTPEntry(t *testing.T) {
	t.Parallel()

	p, err := policy.New(policy.Config{AllowDomainSuffix: ".svc.cluster.local"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	patcher := &fakePatcher{}
	s := NewServer(ServerConfig{
		Policy:      p,
		Patcher:     patcher,
		Store:       store.NewInMemory(),
		AutoPatch:   true,
		AllowSuffix: ".svc.cluster.local",
	})

	err = s.handleHTTPEntry(context.Background(), &accesslogdatav3.HTTPAccessLogEntry{
		Request: &accesslogdatav3.HTTPRequestProperties{
			RequestHeaders: map[string]string{
				"x-source-namespace":   "team-a",
				"x-source-workload":    "payments",
				"x-original-authority": "echo.team-b.svc.cluster.local",
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if patcher.host != "team-b/echo.team-b.svc.cluster.local" {
		t.Fatalf("unexpected host entry: %s", patcher.host)
	}
}

func TestParseHostFromUpstreamCluster(t *testing.T) {
	t.Parallel()

	host, port, err := parseHostFromUpstreamCluster("outbound|443||api.team-b.svc.cluster.local")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if host != "api.team-b.svc.cluster.local" || port != 443 {
		t.Fatalf("unexpected result host=%s port=%d", host, port)
	}
}

func TestStoreFallbackTimestampMonotonic(t *testing.T) {
	t.Parallel()

	st := store.NewInMemory()
	first := st.RecordFallback(store.SourceKey{Namespace: "a", Workload: "b"}, store.DestKey{Namespace: "c", Service: "d"}, "http", time.Unix(1, 0))
	second := st.RecordFallback(store.SourceKey{Namespace: "a", Workload: "b"}, store.DestKey{Namespace: "c", Service: "d"}, "http", time.Unix(2, 0))
	if !second.LastSeen.After(first.FirstSeen) {
		t.Fatal("expected last seen to advance")
	}
}
