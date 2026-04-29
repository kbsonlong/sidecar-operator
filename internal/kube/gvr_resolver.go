package kube

import (
	"fmt"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
)

func ResolveIstioGVRs(disco discovery.DiscoveryInterface) (schema.GroupVersionResource, schema.GroupVersionResource, error) {
	if disco == nil {
		return schema.GroupVersionResource{}, schema.GroupVersionResource{}, fmt.Errorf("discovery client is required")
	}

	sidecar, err := ResolveGVR(disco, "networking.istio.io", "sidecars", []string{"v1beta1", "v1alpha3"})
	if err != nil {
		return schema.GroupVersionResource{}, schema.GroupVersionResource{}, err
	}

	envoy, err := ResolveGVR(disco, "networking.istio.io", "envoyfilters", []string{"v1alpha3", "v1beta1", "v1"})
	if err != nil {
		return schema.GroupVersionResource{}, schema.GroupVersionResource{}, err
	}

	return sidecar, envoy, nil
}

func ResolveGVR(disco discovery.DiscoveryInterface, group, resource string, candidateVersions []string) (schema.GroupVersionResource, error) {
	if disco == nil {
		return schema.GroupVersionResource{}, fmt.Errorf("discovery client is required")
	}
	if group == "" || resource == "" {
		return schema.GroupVersionResource{}, fmt.Errorf("group and resource are required")
	}
	if len(candidateVersions) == 0 {
		return schema.GroupVersionResource{}, fmt.Errorf("candidate versions are required")
	}

	for _, v := range candidateVersions {
		gv := group + "/" + v
		rl, err := disco.ServerResourcesForGroupVersion(gv)
		if err != nil || rl == nil {
			continue
		}
		for _, r := range rl.APIResources {
			if r.Name == resource {
				return schema.GroupVersionResource{Group: group, Version: v, Resource: resource}, nil
			}
		}
	}

	return schema.GroupVersionResource{}, fmt.Errorf("resource not served: %s/%s (candidates=%v)", group, resource, candidateVersions)
}
