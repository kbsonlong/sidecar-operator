package kube

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestEnsureEnvoyFilterLuaSuffix(t *testing.T) {
	t.Parallel()

	obj := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"spec": map[string]interface{}{
				"configPatches": []interface{}{
					map[string]interface{}{
						"applyTo": "HTTP_FILTER",
						"patch": map[string]interface{}{
							"value": map[string]interface{}{
								"typed_config": map[string]interface{}{
									"inline_code": `local suffix = ".svc.cluster.local"`,
								},
							},
						},
					},
				},
			},
		},
	}

	next, changed, err := ensureEnvoyFilterLuaSuffix(obj, ".corp.local")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !changed {
		t.Fatal("expected changed")
	}
	if !strings.Contains(next.Object["spec"].(map[string]interface{})["configPatches"].([]interface{})[0].(map[string]interface{})["patch"].(map[string]interface{})["value"].(map[string]interface{})["typed_config"].(map[string]interface{})["inline_code"].(string), `.corp.local`) {
		t.Fatal("expected suffix replaced")
	}
}

func TestRenderTransparentFallbackLua_UsesSuffix(t *testing.T) {
	t.Parallel()

	out, err := renderTransparentFallbackLua(".corp.local")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(out, `local suffix = ".corp.local"`) {
		t.Fatal("expected suffix in lua")
	}
	if strings.Contains(out, ".svc.cluster.local") {
		t.Fatal("did not expect hard-coded cluster.local")
	}
}
