package kube

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestEnsureEnvoyFilterBypassHosts(t *testing.T) {
	t.Parallel()

	obj := newBypassEnvoyFilter("team-a", "payments", "app", "sidecar-operator.io/managed", "true", "app.kubernetes.io/managed-by", "sidecar-operator")
	next, changed, err := ensureEnvoyFilterBypassHosts(obj, []string{"echo.team-b.svc.cluster.local", "api.team-b.svc.cluster.local"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !changed {
		t.Fatal("expected changed")
	}

	if !strings.Contains(renderInlineCode(next), `bypass["echo.team-b.svc.cluster.local"] = true`) {
		t.Fatal("expected bypass host inserted")
	}

	_, changed, err = ensureEnvoyFilterBypassHosts(next, []string{"echo.team-b.svc.cluster.local"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if changed {
		t.Fatal("expected noop")
	}
}

func renderInlineCode(obj *unstructured.Unstructured) string {
	patches, _, _ := unstructured.NestedSlice(obj.Object, "spec", "configPatches")
	cp := patches[0].(map[string]interface{})
	patch := cp["patch"].(map[string]interface{})
	value := patch["value"].(map[string]interface{})
	typed := value["typed_config"].(map[string]interface{})
	return typed["inline_code"].(string)
}
