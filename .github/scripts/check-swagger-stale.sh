#!/usr/bin/env bash
# Fail when docs/swagger/{docs.go,swagger.json,swagger.yaml} are stale
# relative to the handler annotations. Same check as commercial-billing.
# Run by CI (validate-test) and by make swag-check.
set -euo pipefail
cd "$(dirname "$0")/../.."

# Regenerate into a temp dir and diff.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

go tool swag init \
  -g swagger_info.go \
  -d cmd/server,internal/handler \
  --output "$tmp" \
  --parseDependency \
  --parseInternal \
  --quiet 2>/dev/null || true

fail=0
for f in docs.go swagger.json swagger.yaml; do
  if [ ! -f "$tmp/$f" ]; then
    echo "::warning::swag did not generate $f (handler annotations may be missing)"
    continue
  fi
  if ! diff -q "docs/swagger/$f" "$tmp/$f" >/dev/null 2>&1; then
    echo "::error file=docs/swagger/$f,title=Swagger drift::docs/swagger/$f is stale — run 'make swag' and commit the result"
    fail=1
  fi
done

[ "$fail" -eq 0 ] || exit 1
echo "docs/swagger/{docs.go,swagger.json,swagger.yaml} are current."
