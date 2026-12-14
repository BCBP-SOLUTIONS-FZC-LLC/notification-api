# notification-api — Metric Registry Proposals

Metrics under review for promotion to Tier 2 (domain-shared `notifications_*`) or for new Tier 3 additions. Each entry records the rationale, the proposal state, and the ratification outcome.

Ratification process: a Tier 2 proposal requires approval from the Notification domain tech lead and the platform observability governance board. A new Tier 3 metric requires notification-api team decision only (update `docs/observability/metric-registry.md` and `.metricslint.yaml` in the same PR).

---

## Active proposals

*(none at this time)*

---

## Accepted proposals

*(none yet — service is pre-release)*

---

## Rejected proposals

*(none)*

---

## Guidance for submitting a proposal

For a **Tier 2** (`notifications_*`) proposal:
1. Open a PR adding the metric to `notification-common/pkg/notifmetrics` with its semantic definition, required const labels, and allowed dimension values.
2. Include the rationale: why must `notification-router`, `notification-dispatcher`, and `notification-jobs` emit the same metric with identical semantics?
3. Tag the platform observability team for review.
4. On approval: add to `notification-common` LLD §11.2 and to this service's `docs/observability/metric-registry.md`.

For a **Tier 3** (`notification_api_*`) addition:
1. Add the counter/histogram to `internal/metrics/metrics.go` and to `.metricslint.yaml`.
2. Update `docs/observability/metric-registry.md` with the full entry.
3. The pre-commit `make metrics-lint` and CI will gate the PR on a valid `.metricslint.yaml`.
