# Repository Guidelines

## Project Structure & Module Organization

This repository is a lightweight Go scaffold for a sidecar-focused operator.

- `cmd/operator/`: main process entrypoint and HTTP endpoints.
- `internal/config/`: flag parsing and runtime configuration.
- `internal/controller/`: reconcile loop and future Kubernetes control logic.
- `README.md`: quick-start and high-level intent.
- `Makefile`, `Dockerfile`: local workflow and container build baseline.

Keep new application code under `internal/`. Add new binaries under `cmd/<name>/` only when they are independently runnable.

## Build, Test, and Development Commands

- `make build`: compile all packages with `go build ./...`.
- `make test`: run unit tests with `go test ./...`.
- `make lint`: run static checks with `go vet ./...`.
- `make run`: start the operator locally.

Direct examples:

```bash
go run ./cmd/operator --log-level=debug --reconcile-interval=10s
go test ./... -cover
```

## Coding Style & Naming Conventions

Use standard Go formatting and defaults:

- Run `gofmt -w` on edited Go files before submitting.
- Use tabs as produced by `gofmt`; do not hand-align code.
- Keep package names short and lowercase, such as `config` or `controller`.
- Exported names use `CamelCase`; unexported helpers use `camelCase`.
- Name tests `TestXxx` in `*_test.go` files.

Prefer small packages with clear responsibilities. Keep CLI flags and config fields descriptive, for example `metrics-listen-addr`.

## Testing Guidelines

Use Go’s built-in `testing` package. Place tests beside the code they cover, for example `internal/config/config_test.go`. Add table-driven tests for parsing, validation, and reconcile behavior where practical. Run `make test` before opening a PR; use `go test ./... -cover` when changing logic substantially.

## Commit & Pull Request Guidelines

There is no established git history yet. Use short, imperative commit messages, optionally scoped, such as `feat: add kube client bootstrap` or `test: cover config validation`.

PRs should include:

- a brief summary of behavior changed
- test evidence (`make test`, `make lint`, etc.)
- linked issue or task when applicable
- config or API impact called out explicitly

## Security & Configuration Tips

Do not commit kubeconfigs, secrets, or cluster-specific credentials. Prefer flags or environment-driven configuration, and document any new runtime settings in `README.md`.
