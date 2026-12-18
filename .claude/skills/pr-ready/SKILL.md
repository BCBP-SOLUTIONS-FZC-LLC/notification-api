---
name: pr-ready
description: Run the full notification-api pre-PR quality gate in order — fmt-check, vet, lint, guards, arch-lint, swag-check, test-unit, vuln-check. Stops and reports on the first failure with the relevant output lines.
disable-model-invocation: true
---

Run the following `make` targets in order from the project root. Stop on the first
non-zero exit and report: which step failed, the last 30 lines of output, and the
command to re-run just that step.

Steps (in order):
1. `make fmt-check`      — gofmt formatting check (mirrors CI)
2. `make vet`            — go vet (default + postgres build tag)
3. `make lint`           — golangci-lint (default + postgres build tag)
4. `make guards`         — NOT-OPS-1 (pgcommon invariant) + NOT-OPS-2 (repo table access)
5. `make arch-lint`      — go-arch-lint Clean Architecture dependency rules
6. `make swag-check`     — fail if docs/swagger/ is stale vs handler annotations
7. `make test-unit`      — unit tests only, no Docker required
8. `make vuln-check`     — govulncheck binary mode

If all 8 pass, print exactly: "✓ All pre-PR checks passed — safe to open PR."

Do not run `make test-postgres` or `make trivy` here (they require Docker and are slow;
run them separately with `make test-postgres` and `make trivy` before the final push).
