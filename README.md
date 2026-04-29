# sidecar-operator

`sidecar-operator` is a lightweight Istio operator that learns per-workload outbound dependencies from Envoy gRPC access logs and incrementally patches workload-specific `Sidecar` and bypass `EnvoyFilter` resources.

## Documentation

- See `docs/`:
  - `docs/development.md`
  - `docs/integration.md`
  - `docs/testing.md`

## What it does

- Receives fallback access logs from an Istio fallback gateway over gRPC ALS.
- Learns `(source workload -> destination service)` edges.
- Creates or updates workload-specific `Sidecar` resources with precise `spec.egress.hosts`.
- Creates or updates workload-specific bypass `EnvoyFilter` resources so learned HTTP hosts stop flowing through fallback.
- Batches learned hosts per workload to reduce Kubernetes writes and xDS churn.

## Current scope

- Implemented end to end in controller code: HTTP/HTTP2 fallback learning and patching.
- Implemented in controller code: TCP/TLS ALS parsing via SNI or upstream cluster name.
- Included manifests: HTTP fallback path via `istio-egressgateway`.
- Not included yet: a complete transparent TLS fallback data-plane manifest set.

## Run locally

```bash
make test
make build
go run ./cmd/operator \
  --kubeconfig=$HOME/.kube/config \
  --als-listen-addr=:9000 \
  --metrics-listen-addr=:9090 \
  --allow-domain-suffix=.svc.cluster.local
```

## Key flags

- `--base-egress-hosts`: baseline hosts always present on managed workload `Sidecar` objects.
- `--managed-workload-label-key` / `--managed-workload-label-value`: labels used in generated selectors.
- `--workload-selector-label-key`: label whose value matches the workload name, default `app`.
- `--autopatch-flush-interval`, `--autopatch-max-batch`, `--autopatch-idle-evict`: batch patch tuning.

## Manifests

- `manifests/operator`: service account, RBAC, service, deployment.
- `manifests/fallback-gateway/option-b-egressgateway`: fallback gateway resources for `istio-egressgateway`.
- `manifests/demo`: transparent fallback `EnvoyFilter` example for managed workloads.
