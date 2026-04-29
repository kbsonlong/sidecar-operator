package kube

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	fakediscovery "k8s.io/client-go/discovery/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestResolveIstioGVRs(t *testing.T) {
	t.Parallel()

	disco := &fakediscovery.FakeDiscovery{
		Fake: &k8stesting.Fake{},
	}
	disco.Resources = []*metav1.APIResourceList{
		{
			GroupVersion: "networking.istio.io/v1beta1",
			APIResources: []metav1.APIResource{{Name: "sidecars"}},
		},
		{
			GroupVersion: "networking.istio.io/v1alpha3",
			APIResources: []metav1.APIResource{{Name: "envoyfilters"}},
		},
	}

	sidecar, envoy, err := ResolveIstioGVRs(disco)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if sidecar.Resource != "sidecars" || envoy.Resource != "envoyfilters" {
		t.Fatalf("unexpected gvrs sidecar=%v envoy=%v", sidecar, envoy)
	}
}
