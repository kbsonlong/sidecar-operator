package policy

import "testing"

func TestParseDestinationsCSV(t *testing.T) {
	t.Parallel()

	got, err := ParseDestinationsCSV("team-a/api,team-b/web")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(got))
	}
}

func TestPolicyPortAllowed(t *testing.T) {
	t.Parallel()

	p, err := New(Config{
		AllowDomainSuffix: ".svc.cluster.local",
		AllowPorts:        map[uint32]struct{}{443: {}},
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !p.PortAllowed(443) {
		t.Fatal("expected port 443 allowed")
	}
	if p.PortAllowed(80) {
		t.Fatal("expected port 80 rejected")
	}
}
