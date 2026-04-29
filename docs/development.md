# 开发文档

## 环境准备

- Go：见 [go.mod](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/go.mod)（`go 1.22.0`）
- Kubernetes（可选但常用）：用于本地/集群验证
- kubectl、kustomize（可选）：用于应用 manifests（项目使用 `kubectl apply -k`）

## 快速开始（本地运行）

项目提供了最小化的 Make 目标：

```bash
make test
make build
make run
```

如需显式指定 kubeconfig（本地连接集群）：

```bash
go run ./cmd/operator \
  --kubeconfig="$HOME/.kube/config" \
  --als-listen-addr=:9000 \
  --metrics-listen-addr=:9090 \
  --allow-domain-suffix=.svc.cluster.local
```

## 日志与可观测性

### 日志

- 日志为 JSON 格式，使用 `--log-level` 控制级别（`debug/info/warn/error`）。
- 启动时会打印 ALS gRPC 与 metrics HTTP 的监听地址（见 [main.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/cmd/operator/main.go)）。

### HTTP 端点

默认监听 `--metrics-listen-addr`（默认 `:9090`）：

- `GET /metrics`：Prometheus 指标
- `GET /healthz`：存活探针
- `GET /readyz`：就绪探针

指标定义见 [metrics.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/metrics/metrics.go)：

- `fallback_events_total{protocol}`
- `fallback_events_rejected_total{protocol,reason}`
- `sidecar_operator_patch_total{resource,result}`
- `sidecar_operator_autopatch_flush_total{result}`

## 代码结构（面向开发者）

- ALS 接收与解析：从日志中提取 source/destination，并触发学习与 patch
  - [server.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/als/server.go)
- 策略校验（白名单/后缀/端口）：决定哪些事件允许被学习
  - [policy.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/policy/policy.go)
- 存储（内存）：记录观察到的依赖边
  - [store.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/store/store.go)
- 防抖批量 autopatch：把“学习到的 host”合并、节流后再写入 Kubernetes
  - [debounced_batch_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/debounced_batch_patcher.go)
- Kubernetes patcher：
  - Sidecar：维护 `spec.egress.hosts`
    - [sidecar_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/sidecar_patcher.go)
  - bypass EnvoyFilter：维护 Lua bypass 表
    - [envoyfilter_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/envoyfilter_patcher.go)
  - 聚合 patch：一次学习同时更新 Sidecar + EnvoyFilter
    - [workload_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/workload_patcher.go)

## 常用配置项（开发调试视角）

配置全部来自命令行参数（见 [config.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/config/config.go)）。

- `--dry-run`：只接收日志并记录/打点，不写入 Kubernetes 资源
- `--allow-domain-suffix`：仅学习该后缀内的 destination（默认 `.svc.cluster.local`）
- `--base-egress-hosts`：每个被管理 workload 的 Sidecar 基础 hosts（默认 `istio-system/*,kube-system/*`）
- `--managed-workload-label-key/value`：生成资源 selector 中用于“被管理 workload”的标签（默认 `sidecar-operator.io/managed=true`）
- `--workload-selector-label-key`：生成资源 selector 中，用 workload 名作为 value 的标签 key（默认 `app`）
- `--autopatch-flush-interval` / `--autopatch-max-batch` / `--autopatch-idle-evict`：批量写入节流参数

## 生成容器镜像（可选）

项目包含 [Dockerfile](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/Dockerfile)：

```bash
docker build -t sidecar-operator:dev .
```

