# 文档索引

sidecar-operator 是一个轻量级 Istio operator：通过接收 Envoy gRPC Access Log Service（ALS）日志来学习“每个工作负载的出站依赖”，并增量更新该工作负载专属的 Istio `Sidecar` 与 bypass `EnvoyFilter` 资源。

## 你可能在找什么

- 开发与本地运行：见 [development.md](./development.md)
- 集成与部署（Kubernetes/Istio 清单、接入 fallback gateway、工作负载打标）：见 [integration.md](./integration.md)
- 测试（单元测试、手工集成验证、观测指标）：见 [testing.md](./testing.md)

## 核心概念（快速理解）

- **fallback gateway**：当工作负载对某些目标的出站访问不被允许时，将流量导向一个网关（示例清单基于 `istio-egressgateway`）。
- **ALS 日志**：fallback gateway 通过 `envoy.access_loggers.http_grpc` 把访问日志发送到 sidecar-operator（gRPC，默认端口 `9000`）。
- **学习结果**：
  - 为每个“被管理”的工作负载创建/更新一个 `Sidecar`，把已学习到的 host 追加到 `spec.egress.hosts`（降低出站放行范围）。
  - 为每个“被管理”的工作负载创建/更新一个 bypass `EnvoyFilter`，当请求命中已学习的 host 时，写入 `x-sidecar-operator-bypass=1`，从而绕过 transparent fallback 的改写逻辑，减少重复走 fallback。

