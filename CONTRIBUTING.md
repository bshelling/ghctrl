# Contributing to ghctrl

Thanks for your interest! Issues and pull requests are welcome.

## Getting started

```bash
make build race lint   # build, run tests with the race detector, vet/staticcheck
```

CI runs the same `make race` (on the Go version in `go.mod` and the latest release) and `make lint` with staticcheck plus a gofmt check. To run staticcheck locally: `go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...`.

`CLAUDE.md` describes the architecture, layering, and test harnesses in detail.

## Guidelines

- Keep changes focused; one feature or fix per pull request.
- Add tests for new behavior. GitHub API calls are tested against the fake
  server in `internal/github/github_test.go`; UI states in `internal/ui/model_test.go`.
  Please don't write tests that hit real repositories.
- Update `SHORTCUTS.md` whenever you add or change a key, action, or subcommand.
- Run `make fmt lint race` before opening a pull request.
- Never commit tokens, personal config (`~/.config/ghctrl/config.yaml`), or
  real repository names from private organizations; use `your-org/your-repo`.

By contributing, you agree that your contributions are licensed under the MIT License.
