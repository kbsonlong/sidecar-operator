package config

import (
	"flag"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

type Config struct {
	KubeconfigPath            string
	ALSAddr                   string
	MetricsAddr               string
	LogLevel                  slog.Level
	DryRun                    bool
	AllowDomainSuffix         string
	AllowNamespacesCSV        string
	AllowDestinationsCSV      string
	AllowPortsCSV             string
	BaseEgressHosts           []string
	ManagedResourceLabelKey   string
	ManagedResourceLabelValue string
	ManagedWorkloadLabelKey   string
	ManagedWorkloadLabelValue string
	WorkloadSelectorLabelKey  string
	TransparentFallbackNS     string
	TransparentFallbackName   string
	TransparentFallbackReconcileInterval time.Duration
	AutoPatchFlushInterval    time.Duration
	AutoPatchMaxBatch         int
	AutoPatchIdleEvict        time.Duration
}

func Parse() (Config, error) {
	var cfg Config
	var logLevel string
	var baseHostsCSV string

	flag.StringVar(&cfg.KubeconfigPath, "kubeconfig", "", "kubeconfig path (empty for in-cluster)")
	flag.StringVar(&cfg.ALSAddr, "als-listen-addr", ":9000", "gRPC listen address for Envoy access logs")
	flag.StringVar(&cfg.MetricsAddr, "metrics-listen-addr", ":9090", "HTTP listen address for health and metrics")
	flag.StringVar(&logLevel, "log-level", "info", "log level: debug, info, warn, error")
	flag.BoolVar(&cfg.DryRun, "dry-run", false, "dry-run mode (accept logs but do not write Kubernetes resources)")
	flag.StringVar(&cfg.AllowDomainSuffix, "allow-domain-suffix", ".svc.cluster.local", "allowed destination suffix")
	flag.StringVar(&cfg.AllowNamespacesCSV, "allow-namespaces", "", "comma-separated allowed destination namespaces (empty means all)")
	flag.StringVar(&cfg.AllowDestinationsCSV, "allow-destinations", "", "comma-separated allowed destinations in namespace/service format")
	flag.StringVar(&cfg.AllowPortsCSV, "allow-ports", "", "comma-separated allowed destination ports")
	flag.StringVar(&baseHostsCSV, "base-egress-hosts", "istio-system/*,kube-system/*", "comma-separated baseline egress.hosts added to each managed workload sidecar")
	flag.StringVar(&cfg.ManagedResourceLabelKey, "managed-resource-label-key", "app.kubernetes.io/managed-by", "label key applied to resources created by this controller")
	flag.StringVar(&cfg.ManagedResourceLabelValue, "managed-resource-label-value", "sidecar-operator", "label value applied to resources created by this controller")
	flag.StringVar(&cfg.ManagedWorkloadLabelKey, "managed-workload-label-key", "sidecar-operator.io/managed", "workload label key used by generated selectors")
	flag.StringVar(&cfg.ManagedWorkloadLabelValue, "managed-workload-label-value", "true", "workload label value used by generated selectors")
	flag.StringVar(&cfg.WorkloadSelectorLabelKey, "workload-selector-label-key", "app", "label key whose value matches the source workload name")
	flag.StringVar(&cfg.TransparentFallbackNS, "transparent-fallback-namespace", "istio-system", "namespace containing the transparent fallback EnvoyFilter")
	flag.StringVar(&cfg.TransparentFallbackName, "transparent-fallback-name", "transparent-fallback-managed", "name of the transparent fallback EnvoyFilter to patch")
	flag.DurationVar(&cfg.TransparentFallbackReconcileInterval, "transparent-fallback-reconcile-interval", 30*time.Second, "reconcile interval to ensure transparent fallback EnvoyFilter exists (0 disables)")
	flag.DurationVar(&cfg.AutoPatchFlushInterval, "autopatch-flush-interval", 5*time.Second, "debounce flush interval for batch patching")
	flag.IntVar(&cfg.AutoPatchMaxBatch, "autopatch-max-batch", 50, "max learned hosts per workload before early flush")
	flag.DurationVar(&cfg.AutoPatchIdleEvict, "autopatch-idle-evict", 10*time.Minute, "idle time before evicting pending workload state")
	flag.Parse()

	level, err := parseLogLevel(logLevel)
	if err != nil {
		return Config{}, err
	}
	cfg.LogLevel = level
	cfg.BaseEgressHosts = ParseCSV(baseHostsCSV)
	if len(cfg.BaseEgressHosts) == 0 {
		return Config{}, fmt.Errorf("base-egress-hosts must not be empty")
	}

	return cfg, nil
}

func ParseCSV(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}

	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unsupported log level %q", raw)
	}
}
