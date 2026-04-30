# 集成文档

本节从“装到集群里能跑起来”出发，描述 sidecar-operator 与 Istio fallback gateway 的集成方式、需要的工作负载标签，以及关键参数如何影响行为。

## 总体数据流

```mermaid
flowchart LR
  WL[Workload<br/>被管理的 sidecar] -->|出站请求| TF[transparent fallback<br/>（EnvoyFilter/Lua 改写）]
  TF -->|导向| GW[Fallback Gateway<br/>istio-egressgateway]
  GW -->|HTTP gRPC ALS| OP[sidecar-operator<br/>gRPC :9000]
  OP -->|patch| SC[Istio Sidecar<br/>spec.egress.hosts]
  OP -->|patch| EF[bypass EnvoyFilter<br/>Lua bypass 表]
  EF --> TF
```

## 1. 部署 sidecar-operator

Operator 的清单位于 [manifests/operator](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/operator)（包含 ServiceAccount、RBAC、Service、Deployment）。

直接应用：

```bash
kubectl apply -k manifests/operator
```

### 镜像与参数

- 默认 Deployment 使用镜像 `sidecar-operator:dev`（见 [deployment.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/operator/deployment.yaml)）。
- 你需要确保该镜像在集群节点可拉取（例如推送到镜像仓库，或在本地集群加载）。
- 当前清单只显式设置了少量参数：
  - `--als-listen-addr=:9000`
  - `--metrics-listen-addr=:9090`
  - `--allow-domain-suffix=.svc.cluster.local`

更多 flags 见 [config.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/config/config.go)，在生产环境通常会至少关注：

- `--dry-run`：上线前建议先开启验证链路（只接收日志，不写资源）
- `--allow-namespaces` / `--allow-destinations` / `--allow-ports`：限制可学习范围
- `--base-egress-hosts`：每个 Sidecar 的基础放行列表

### RBAC 权限范围

ClusterRole 允许对以下资源 `get/list/watch/create/update/patch`（见 [rbac.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/operator/rbac.yaml)）：

- `networking.istio.io`：`sidecars`、`envoyfilters`、`gateways`、`virtualservices`
- core：`services`（只读）

## 2. 部署 fallback gateway（option-b: istio-egressgateway）

示例清单位于：

- [manifests/fallback-gateway/option-b-egressgateway](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/fallback-gateway/option-b-egressgateway)

应用：

```bash
kubectl apply -f manifests/fallback-gateway/option-b-egressgateway/
```

该目录里的 [envoyfilter.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/fallback-gateway/option-b-egressgateway/envoyfilter.yaml) 做了两件关键事：

1. 为 egressgateway 增加一个名为 `als_cluster` 的上游 cluster，指向 `sidecar-operator.istio-system.svc.cluster.local:9000`
2. 在 `18080` 监听器上配置 `envoy.access_loggers.http_grpc`，把 access log 通过 ALS 发给 operator，并把这些 headers 追加到日志中：
   - `x-source-namespace`
   - `x-source-workload`
   - `x-original-authority`
   - `x-downstream-peer-metadata-id`

## 3. 让工作负载“受管”（workload 标签约定）

Operator 生成的 `Sidecar` / bypass `EnvoyFilter` 会带一个 `workloadSelector.labels`，默认包含两类 label（见 [sidecar_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/sidecar_patcher.go) 与 [envoyfilter_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/envoyfilter_patcher.go)）：

1. “受管开关”标签（默认）：
   - `sidecar-operator.io/managed: "true"`
2. “workload 名匹配”标签（默认 key 为 `app`）：
   - `app: <workloadName>`

因此，一个最小可用的方式是：确保你的 Pod/Workload 上存在这两个标签，且 `app` 的值与你希望 operator 认为的 workload 名一致。

如果你的团队用的不是 `app` 标签，也可以通过 `--workload-selector-label-key` 修改。

## 4. 启用 transparent fallback（示例 EnvoyFilter）

仓库提供了一个示例的 transparent fallback EnvoyFilter：

- [manifests/demo/transparent-fallback-envoyfilter.yaml](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/manifests/demo/transparent-fallback-envoyfilter.yaml)

operator 启动时会确保目标 EnvoyFilter（默认 `istio-system/transparent-fallback-managed`）存在并可用，不需要手动应用该清单。

这个 EnvoyFilter 会在出站 HTTP 请求上把 `:authority/host` 改写为 `fallback-gateway.istio-system.svc.cluster.local`，并把原 host 写到 `x-original-authority`。

### suffix 自动修补

operator 会把目标 EnvoyFilter 的 Lua 代码中的 `local suffix = "..."` 修改为当前 `--allow-domain-suffix`，避免数据面与控制面使用的 suffix 不一致（实现见 [transparent_fallback.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/transparent_fallback.go)）。

### 自愈（被误删自动补齐）

operator 会按 `--transparent-fallback-reconcile-interval` 定期确保该 EnvoyFilter 存在并可用（默认 30s，设为 `0` 可禁用）。

## 5. 学习到的资源长什么样

当 operator 从 ALS 日志中成功解析出 `(source workload -> destination service)` 后，会构造 hostEntry 并触发 patch（见 [server.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/als/server.go)）：

- Sidecar hostEntry 形如：`<dstNamespace>/<dstService>.<dstNamespace><allowSuffix>`
  - 例：`team-b/api.team-b.svc.cluster.local`
- bypass EnvoyFilter hostEntry 形如：`<dstService>.<dstNamespace><allowSuffix>`
  - 例：`api.team-b.svc.cluster.local`

并通过防抖批量器减少写入（见 [debounced_batch_patcher.go](file:///Users/zengshenglong/Code/GoWorkSpace/sidecar-operator/internal/kube/debounced_batch_patcher.go)）：

- `--autopatch-flush-interval`：定时 flush
- `--autopatch-max-batch`：单 workload 攒满提前 flush
- `--autopatch-idle-evict`：长时间无新增清理内存状态
