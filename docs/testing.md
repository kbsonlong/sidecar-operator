# 测试文档

## 1. 单元测试与静态检查

项目的标准测试入口在 [Makefile](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/Makefile)：

```bash
make test
make lint
```

也可以直接运行：

```bash
go test ./...
go vet ./...
```

仓库内已包含覆盖关键逻辑的测试（例如 ALS 解析、policy 校验、patcher 行为、batch/flush 行为等），目录在：

- [internal/als](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/als)
- [internal/policy](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/policy)
- [internal/kube](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube)

## 2. 手工集成验证（建议流程）

这部分不依赖仓库内的 e2e 框架（当前未提供），目标是用最少的步骤验证：

1) fallback gateway 确实向 operator 发送 ALS  
2) operator 能从日志中解析出 source/destination  
3) operator 能创建/更新 Sidecar 与 bypass EnvoyFilter  
4) metrics 能反映链路是否健康

### 2.1 部署并连通链路

1. 部署 operator（或本地运行并连到集群）

```bash
kubectl apply -k manifests/operator
```

2. 部署 fallback gateway（option-b）

```bash
kubectl apply -f manifests/fallback-gateway/option-b-egressgateway/
```

3. 确认 transparent fallback EnvoyFilter 已就绪

operator 启动时会确保 `istio-system/transparent-fallback-managed` 存在并自动修补 suffix，通常不需要手动应用示例清单。

### 2.2 准备一个“受管”工作负载

确保目标工作负载（Pod/Deployment）具备以下标签（默认配置下）：

- `sidecar-operator.io/managed: "true"`
- `app: <workloadName>`

说明与可配置项见 [integration.md](./integration.md)。

### 2.3 触发 fallback（产生 ALS）

触发方式取决于你的数据面策略（例如某些出站目的地默认会被导向 fallback gateway）。当 fallback gateway 接收到请求并发出 ALS 后，可以按以下方式确认：

1. operator 日志出现“收到/解析 access log”以及“学习到的依赖边”等信息  
   - 逻辑入口：[server.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/als/server.go)
2. operator metrics 增加：
   - `fallback_events_total{protocol="http"}`（或 tcp）
   - 若被拒绝：`fallback_events_rejected_total{reason=...}`

### 2.4 验证资源被创建/更新

1. 查看 Sidecar（按命名空间筛选）

```bash
kubectl get sidecar -A
```

2. 查看 EnvoyFilter（bypass 与 transparent fallback）

```bash
kubectl get envoyfilter -A
```

如果你先用 `--dry-run=true` 启动 operator：

- 能看到 `fallback_events_total` 增长
- 但不会创建/更新任何 Sidecar/EnvoyFilter（见 [main.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/cmd/operator/main.go) 中 `AutoPatch: !cfg.DryRun`，以及各 patcher 的 dry-run 分支）

## 3. 常见故障定位

### 3.1 没有收到 ALS

- 检查 fallback gateway 的 EnvoyFilter 是否已应用：
  - [fallback-gateway envoyfilter.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/fallback-gateway/option-b-egressgateway/envoyfilter.yaml)
- 确认 ALS cluster 指向的地址/端口正确：
  - `sidecar-operator.istio-system.svc.cluster.local:9000`
- 确认 operator Service/Deployment 正常：
  - [service.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/operator/service.yaml)
  - [deployment.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/operator/deployment.yaml)

### 3.2 收到 ALS 但事件被拒绝

查看 `fallback_events_rejected_total{reason=...}` 与日志；常见原因：

- destination 不满足 `--allow-domain-suffix`（默认 `.svc.cluster.local`）
- `--allow-namespaces` / `--allow-destinations` / `--allow-ports` 策略限制

相关逻辑：

- 解析与校验： [server.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/als/server.go)
- 策略判断： [policy.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/policy/policy.go)

### 3.3 事件通过但资源未更新

优先检查：

- operator 是否启用了 `--dry-run`
- 工作负载是否满足 selector（标签是否匹配）
- RBAC 是否允许创建/更新 `Sidecar` 与 `EnvoyFilter`（见 [rbac.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/operator/rbac.yaml)）

同时可以看 patch 指标：

- `sidecar_operator_patch_total{resource="sidecar|envoyfilter",result="success|error|noop|dry_run"}`

（result 标签取值由 patcher 代码路径决定，定义在 [sidecar_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/sidecar_patcher.go) 与 [envoyfilter_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/envoyfilter_patcher.go) 的打点处。）
