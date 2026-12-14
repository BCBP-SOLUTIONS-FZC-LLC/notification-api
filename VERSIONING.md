# Versioning and releases

This repository is a **deployed Go microservice**, not a library other services `go get` — the `go.mod` module path exists so this repo's own code compiles, not for import by sibling repos. What gets versioned here is the **container image** (`ghcr.io/bcbp-solutions-fzc-llc/notification-api`) and the **Helm chart** (`deploy/helm/`) that deploys it, plus the runtime contract `notification-router`, `notification-jobs`, `Workflow Stream Gateway`, and operators depend on. Versions are published with **Git tags** and described in [CHANGELOG.md](./CHANGELOG.md).

---

## Semantic versioning (SemVer)

We use [SemVer 2.0.0](https://semver.org/): `MAJOR.MINOR.PATCH` (e.g. `v1.2.3`).

| Bump | When you change | Examples |
|---|---|---|
| **MAJOR** | Breaking change in the runtime contract | Removing/renaming a U-*/T-*/I-*/O-*/CB-* route, a produced event `type` or its frozen payload field names, a required env var, a domain error **code**, an incompatible `values.yaml` restructure |
| **MINOR** | New backward-compatible capability | A new endpoint (new ID, never reuse a retired one), a new optional env var / Helm value, a new produced event type, a new `notification_api_*` metric, an additive payload field |
| **PATCH** | Backward-compatible fix | Bug fix, performance improvement, dependency bump with no observable behaviour change, documentation-only correction |

### What counts as the runtime contract

| In scope (SemVer applies) | Out of scope (may change without MAJOR) |
|---|---|
| All 32 active routes across five prefixes (`/api/v1/*`, `/integrations/*`, `/hooks/*`, `/internal/v1/*`, `/asyncapi.yaml`) — method, path, and documented request/response field names | `internal/*` package structure, exported Go identifiers — nothing is imported by another module |
| The 2 produced event `type` names and their payload fields (`NotificationCreated`, `NotificationRead`) | Envelope field order / JSON key sort |
| Domain error **codes** (`internal/adapter/inbound/http/handler/errors.go` and `internal/core/domain/`) and their HTTP statuses | Exact error `message` wording |
| Required env var **names and semantics** (`.env-example`) | Env var **defaults** — tunable without a MAJOR bump unless the new default itself breaks a documented invariant |
| `deploy/helm/values.yaml` top-level key names and shapes consumers actually set | Chart internals not exposed as a `values.yaml` key |
| Prometheus metric **names** (`internal/adapter/outbound/metrics/metrics.go`, three-tier standard) | Metric label cardinality, histogram bucket boundaries |
| `GET /healthz` / `/readyz` existence and meaning | `/swagger/*` and `/asyncapi.yaml` content shape — documentation surfaces |

### Guarantees

- **Pre-`v1.0.0` (current status):** per [SemVer §4](https://semver.org/#spec-item-4), anything may change while the major version is `0`. The table above indicates relative impact within `v0.x`.
- **MAJOR (once `v1` ships):** we avoid breaking changes within `v1.x`. A breaking change ships as `v2.0.0` with migration notes in CHANGELOG.
- **MINOR:** safe to redeploy without changing caller URLs, event subscriptions, or Helm values.
- **PATCH:** drop-in image replacement; upgrade recommended for security fixes.

---

## Supported releases

| Version | Status | Image tag | Notes |
|---|---|---|---|
| *(none tagged)* | **Unreleased** | — | CHANGELOG lives entirely under `[Unreleased]`. No live deployment yet, so no support window has started |

---

## Consume a release

This service is **not** consumed via `go get` — do not add this module as a dependency of another Go service. It is consumed as a **container image** on the mesh (public `/api/v1/*`, internal `/internal/v1/*`, callbacks `/hooks/*`, OAuth `/integrations/*`), via the **Helm chart** in `deploy/helm/`.

### Image tag scheme

| Tag pattern | Produced for | Example (from `v1.2.3`) |
|---|---|---|
| `vMAJOR.MINOR.PATCH` | Every release | `v1.2.3` |
| `vMAJOR.MINOR` | Every release | `v1.2` |
| `vMAJOR` | Every release | `v1` |
| `latest` | Stable releases only (no pre-release suffix) | `latest` |

`ci.yml` pushes the image on every merge to `main` with git SHA / branch tags — pin production by a **release tag or digest**, not `latest` or an untagged `main` build.

### Deploy via Helm

```bash
helm upgrade notification-api ./deploy/helm \
  --install \
  --namespace notification \
  --set image.tag=v1.0.0
```

---

## Maintainer release process

1. **Merge** all changes for the release to `main`.
2. **Update `CHANGELOG.md`** — move `[Unreleased]` entries into a new `## [X.Y.Z] - YYYY-MM-DD` section.
3. **Bump `deploy/helm/Chart.yaml`'s `version`/`appVersion`** to match `X.Y.Z`.
4. **Run `make ci` locally** to confirm everything is green before tagging.
5. **Create and push an annotated tag**:
   ```bash
   git tag -a v1.0.0 -m "v1.0.0"
   git push origin v1.0.0
   ```
6. **Notify consumers** — `notification-router`, `notification-jobs`, `Workflow Stream Gateway` — with upgrade notes if MINOR or MAJOR.

---

## Compatibility matrix

| notification-api | Go (`go.mod`) | Platform libraries |
|---|---|---|
| Unreleased (`main`) | `1.27.5` | `platform-gincommon/v2` v2.10.2, `platform-events/v2` v2.5.0, `platform-pgcommon/v2` v2.2.1 |

---

## Related files

| File | Purpose |
|---|---|
| [CHANGELOG.md](./CHANGELOG.md) | User-facing history per version |
| [README.md](./README.md) | Mental model, API/event overview, local dev |
| [CONTRIBUTING.md](./CONTRIBUTING.md) | Development workflow and PR process |
| [ARCHITECTURE.md](./ARCHITECTURE.md) | Layer model, request flows, security model |
| [docs/lld/](./docs/lld/) | Low-level design document (rev 0.4.0) |
| [.github/workflows/ci.yml](./.github/workflows/ci.yml) | Current image build / Trivy / OWASP pipeline |
| [deploy/helm/Chart.yaml](./deploy/helm/Chart.yaml) | Helm chart version / app version |
| [go.mod](./go.mod) | Module path and minimum Go version |
