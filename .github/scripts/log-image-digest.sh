#!/usr/bin/env bash
# Logs the pushed image digest and tags to the step summary and stdout.
set -euo pipefail
: "${IMAGE_DIGEST:?IMAGE_DIGEST is required}"
: "${IMAGE_TAGS:?IMAGE_TAGS is required}"

echo "Image digest: ${IMAGE_DIGEST}"
echo "Image tags:"
echo "${IMAGE_TAGS}" | tr ',' '\n' | sed 's/^/  /'

if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  {
    echo "### Image pushed to GHCR"
    echo "**Digest:** \`${IMAGE_DIGEST}\`"
    echo "**Tags:**"
    echo "${IMAGE_TAGS}" | tr ',' '\n' | sed 's/^/- `/' | sed 's/$/`/'
  } >> "$GITHUB_STEP_SUMMARY"
fi
