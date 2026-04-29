package kube

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type Config struct {
	KubeconfigPath string
}

type Client struct {
	Dynamic        dynamic.Interface
	Discovery      discovery.DiscoveryInterface
	SidecarGVR     schema.GroupVersionResource
	EnvoyFilterGVR schema.GroupVersionResource
}

func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	_ = ctx

	rc, err := buildRestConfig(cfg.KubeconfigPath)
	if err != nil {
		return nil, err
	}

	dc, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("create dynamic client: %w", err)
	}

	disco, err := discovery.NewDiscoveryClientForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("create discovery client: %w", err)
	}

	sidecarGVR, envoyGVR, err := ResolveIstioGVRs(disco)
	if err != nil {
		return nil, err
	}

	return &Client{
		Dynamic:        dc,
		Discovery:      disco,
		SidecarGVR:     sidecarGVR,
		EnvoyFilterGVR: envoyGVR,
	}, nil
}

func buildRestConfig(kubeconfigPath string) (*rest.Config, error) {
	if kubeconfigPath == "" {
		rc, err := rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("in-cluster config: %w", err)
		}
		return rc, nil
	}

	rc, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}
	return rc, nil
}
