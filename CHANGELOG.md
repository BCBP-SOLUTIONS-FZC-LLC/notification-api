# Changelog

All notable changes to `notification-api` are documented here.
Format: [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

Add a dated entry under `[Unreleased]` in every PR that changes `internal/` or `cmd/`.
Name the LLD revision implemented or changed.

---

## [Unreleased]

### Added
- 2026-12-14: CI pipeline (`ci.yml`, `validate-test.yml`, `validate-quality.yml`,
  `validate-dependencies.yml`, `changelog-check.yml`) — mirrors commercial-billing pattern.
  Guards (NOT-OPS-1, NOT-OPS-2), pre-commit/pre-push hooks, coverage gate ≥ 87%.
- 2026-12-14: `InboxRepo.InsertIfNew` — moves raw `INSERT INTO notifications` from
  `SystemSendService.writeRecipient` into the repo layer (NOT-OPS-2 fix, LLD §3.2).
- Core implementation: 329+ tests, full handler/service/repo layer, observability (LLD rev 0.4.0).
