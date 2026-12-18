#!/usr/bin/env bash
# Writes docker/build-push-action cache-from / cache-to multiline outputs
# (ci.yml build-image job).
#
# The registry cache (REGISTRY_REF) is shared by every ref and read by the
# main push job that publishes the image, so only that job (main only,
# packages: write) writes it. build-image runs with packages: read for every
# event: it reads the registry cache and writes only the GHA cache, which
# GitHub scopes to the ref.
set -euo pipefail

: "${REGISTRY_REF:?REGISTRY_REF is required}"

{
  echo 'from<<EOF'
  echo 'type=gha'
  echo "type=registry,ref=${REGISTRY_REF}"
  echo 'EOF'
  echo 'to<<EOF'
  echo 'type=gha,mode=max'
  echo 'EOF'
} >> "$GITHUB_OUTPUT"
