package config

import (
	"reflect"
	"testing"
)

func TestParseLogLevel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "debug", input: "debug"},
		{name: "info uppercase", input: "INFO"},
		{name: "warn alias", input: "warning"},
		{name: "error", input: "error"},
		{name: "invalid", input: "trace", wantErr: true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := parseLogLevel(tc.input)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
		})
	}
}

func TestParseCSV(t *testing.T) {
	t.Parallel()

	got := ParseCSV(" istio-system/*,kube-system/*,istio-system/* ,, ")
	want := []string{"istio-system/*", "kube-system/*"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected csv parse result: got=%v want=%v", got, want)
	}
}
