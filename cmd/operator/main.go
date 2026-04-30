package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	alsv3 "github.com/envoyproxy/go-control-plane/envoy/service/accesslog/v3"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"sidecar-operator/internal/als"
	"sidecar-operator/internal/config"
	"sidecar-operator/internal/kube"
	"sidecar-operator/internal/metrics"
	"sidecar-operator/internal/policy"
	"sidecar-operator/internal/store"
)

func main() {
	cfg, err := config.Parse()
	if err != nil {
		slog.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	metricsRegistry := metrics.New()

	allowDst, err := policy.ParseDestinationsCSV(cfg.AllowDestinationsCSV)
	if err != nil {
		logger.Error("policy allow-destinations invalid", "err", err)
		os.Exit(1)
	}
	allowPorts, err := policy.ParsePortsCSV(cfg.AllowPortsCSV)
	if err != nil {
		logger.Error("policy allow-ports invalid", "err", err)
		os.Exit(1)
	}

	p, err := policy.New(policy.Config{
		AllowDomainSuffix: cfg.AllowDomainSuffix,
		AllowNamespaces:   policy.ParseCSV(cfg.AllowNamespacesCSV),
		AllowDestinations: allowDst,
		AllowPorts:        allowPorts,
	})
	if err != nil {
		logger.Error("policy init failed", "err", err)
		os.Exit(1)
	}

	kc, err := kube.NewClient(ctx, kube.Config{KubeconfigPath: cfg.KubeconfigPath})
	if err != nil {
		logger.Error("kubernetes client init failed", "err", err)
		os.Exit(1)
	}

	if _, err := kube.EnsureTransparentFallback(
		ctx,
		kc.Dynamic,
		kc.EnvoyFilterGVR,
		cfg.TransparentFallbackNS,
		cfg.TransparentFallbackName,
		cfg.AllowDomainSuffix,
		cfg.ManagedWorkloadLabelKey,
		cfg.ManagedWorkloadLabelValue,
		cfg.ManagedResourceLabelKey,
		cfg.ManagedResourceLabelValue,
		cfg.DryRun,
	); err != nil {
		logger.Warn("ensure transparent fallback failed", "err", err)
	}
	if cfg.TransparentFallbackReconcileInterval > 0 {
		go func() {
			ticker := time.NewTicker(cfg.TransparentFallbackReconcileInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					changed, err := kube.EnsureTransparentFallback(
						ctx,
						kc.Dynamic,
						kc.EnvoyFilterGVR,
						cfg.TransparentFallbackNS,
						cfg.TransparentFallbackName,
						cfg.AllowDomainSuffix,
						cfg.ManagedWorkloadLabelKey,
						cfg.ManagedWorkloadLabelValue,
						cfg.ManagedResourceLabelKey,
						cfg.ManagedResourceLabelValue,
						cfg.DryRun,
					)
					if err != nil {
						logger.Warn("reconcile transparent fallback failed", "err", err)
						continue
					}
					if changed {
						logger.Info("transparent fallback reconciled", "namespace", cfg.TransparentFallbackNS, "name", cfg.TransparentFallbackName)
					}
				}
			}
		}()
	}

	sidecarPatcher := kube.NewSidecarPatcher(kc.Dynamic, kube.SidecarPatcherConfig{
		DryRun:                    cfg.DryRun,
		GVR:                       kc.SidecarGVR,
		BaseHosts:                 cfg.BaseEgressHosts,
		ManagedResourceLabelKey:   cfg.ManagedResourceLabelKey,
		ManagedResourceLabelValue: cfg.ManagedResourceLabelValue,
		ManagedWorkloadLabelKey:   cfg.ManagedWorkloadLabelKey,
		ManagedWorkloadLabelValue: cfg.ManagedWorkloadLabelValue,
		WorkloadSelectorLabelKey:  cfg.WorkloadSelectorLabelKey,
	})
	envoyFilterPatcher := kube.NewEnvoyFilterPatcher(kc.Dynamic, kube.EnvoyFilterPatcherConfig{
		DryRun:                    cfg.DryRun,
		GVR:                       kc.EnvoyFilterGVR,
		ManagedResourceLabelKey:   cfg.ManagedResourceLabelKey,
		ManagedResourceLabelValue: cfg.ManagedResourceLabelValue,
		ManagedWorkloadLabelKey:   cfg.ManagedWorkloadLabelKey,
		ManagedWorkloadLabelValue: cfg.ManagedWorkloadLabelValue,
		WorkloadSelectorLabelKey:  cfg.WorkloadSelectorLabelKey,
	})
	workloadPatcher := kube.NewWorkloadPatcher(sidecarPatcher, envoyFilterPatcher)

	depStore := store.NewInMemory()
	autopatcher := kube.NewDebouncedBatchPatcher(workloadPatcher, metricsRegistry, kube.DebouncedBatchPatcherConfig{
		FlushInterval: cfg.AutoPatchFlushInterval,
		MaxBatch:      cfg.AutoPatchMaxBatch,
		IdleEvict:     cfg.AutoPatchIdleEvict,
	})
	go autopatcher.Run(ctx)

	alsServer := als.NewServer(als.ServerConfig{
		Logger:      logger,
		Policy:      p,
		Patcher:     autopatcher,
		Store:       depStore,
		Metrics:     metricsRegistry,
		AutoPatch:   !cfg.DryRun,
		AllowSuffix: cfg.AllowDomainSuffix,
	})

	grpcSrv := grpc.NewServer()
	alsv3.RegisterAccessLogServiceServer(grpcSrv, alsServer)
	reflection.Register(grpcSrv)

	ln, err := net.Listen("tcp", cfg.ALSAddr)
	if err != nil {
		logger.Error("ALS listen failed", "addr", cfg.ALSAddr, "err", err)
		os.Exit(1)
	}

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.HandlerFor(metricsRegistry.Registry, promhttp.HandlerOpts{}))
	metricsMux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	metricsMux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready"))
	})
	metricsHTTP := &http.Server{
		Addr:              cfg.MetricsAddr,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() {
		logger.Info("ALS gRPC server started", "addr", cfg.ALSAddr, "dryRun", cfg.DryRun)
		errCh <- grpcSrv.Serve(ln)
	}()
	go func() {
		logger.Info("metrics server started", "addr", cfg.MetricsAddr)
		errCh <- metricsHTTP.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "err", err)
		}
	}

	grpcSrv.GracefulStop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = metricsHTTP.Shutdown(shutdownCtx)
}
