package metrics

import "github.com/prometheus/client_golang/prometheus"

type Metrics struct {
	Registry *prometheus.Registry

	FallbackEventsTotal         *prometheus.CounterVec
	FallbackEventsRejectedTotal *prometheus.CounterVec
	PatchTotal                  *prometheus.CounterVec
	AutoPatchFlushTotal         *prometheus.CounterVec
}

func New() *Metrics {
	reg := prometheus.NewRegistry()

	fallbackEventsTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fallback_events_total",
		Help: "Total number of fallback access log events received",
	}, []string{"protocol"})
	fallbackEventsRejectedTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fallback_events_rejected_total",
		Help: "Total number of fallback events rejected by policy or validation",
	}, []string{"protocol", "reason"})
	patchTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "sidecar_operator_patch_total",
		Help: "Total number of patch attempts by resource and result",
	}, []string{"resource", "result"})
	autoPatchFlushTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "sidecar_operator_autopatch_flush_total",
		Help: "Total number of autopatch flush attempts",
	}, []string{"result"})

	reg.MustRegister(fallbackEventsTotal, fallbackEventsRejectedTotal, patchTotal, autoPatchFlushTotal)

	return &Metrics{
		Registry:                    reg,
		FallbackEventsTotal:         fallbackEventsTotal,
		FallbackEventsRejectedTotal: fallbackEventsRejectedTotal,
		PatchTotal:                  patchTotal,
		AutoPatchFlushTotal:         autoPatchFlushTotal,
	}
}
