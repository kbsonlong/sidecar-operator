package kube

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestEnsureSidecarHosts(t *testing.T) {
	t.Parallel()

	obj := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"spec": map[string]interface{}{
				"egress": []interface{}{
					map[string]interface{}{
						"hosts": []interface{}{"istio-system/*"},
					},
				},
			},
		},
	}

	_, changed, err := ensureSidecarHosts(obj, []string{"team-b/echo.team-b.svc.cluster.local", "istio-system/*"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !changed {
		t.Fatal("expected changed")
	}

	_, changed, err = ensureSidecarHosts(obj, []string{"team-b/echo.team-b.svc.cluster.local"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if changed {
		t.Fatal("expected noop")
	}
}

func TestNewManagedSidecar(t *testing.T) {
	t.Parallel()

	obj := newManagedSidecar("team-a", "payments", "app", "sidecar-operator.io/managed", "true", "app.kubernetes.io/managed-by", "sidecar-operator", []string{"istio-system/*"})
	labels, found, err := unstructured.NestedStringMap(obj.Object, "spec", "workloadSelector", "labels")
	if err != nil || !found {
		t.Fatalf("failed reading selector labels: found=%v err=%v", found, err)
	}
	if labels["app"] != "payments" || labels["sidecar-operator.io/managed"] != "true" {
		t.Fatalf("unexpected selector labels: %#v", labels)
	}
}
