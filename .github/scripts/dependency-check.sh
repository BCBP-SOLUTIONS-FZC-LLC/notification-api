#!/usr/bin/env bash
# OWASP Dependency-Check on notification-api's Go module.
# Blocking at CVSS 7 or higher. Suppressions in
# config/dependency-check-suppressions.xml (reason + expiry required).
# NVD data dir is cached by validate-dependencies.yml.
set -euo pipefail

: "${NVD_API_KEY:?NVD_API_KEY secret is required}"

DC_VERSION="10.0.4"
DC_DIR="${RUNNER_TEMP}/dependency-check"
DC_DATA="${DC_DIR}/data"
DC_REPORT="${DC_DIR}/report"

mkdir -p "${DC_DIR}" "${DC_DATA}" "${DC_REPORT}"

# Download DC if not cached.
if [ ! -f "${DC_DIR}/dependency-check.zip" ]; then
  curl -sSL \
    "https://github.com/jeremylong/DependencyCheck/releases/download/v${DC_VERSION}/dependency-check-${DC_VERSION}-release.zip" \
    -o "${DC_DIR}/dependency-check.zip"
  unzip -q "${DC_DIR}/dependency-check.zip" -d "${DC_DIR}"
fi

SUPPRESSION=""
if [ -f "config/dependency-check-suppressions.xml" ]; then
  SUPPRESSION="--suppression config/dependency-check-suppressions.xml"
fi

"${DC_DIR}/dependency-check/bin/dependency-check.sh" \
  --project "notification-api" \
  --scan . \
  --out "target" \
  --format HTML --format JSON \
  --nvdApiKey "${NVD_API_KEY}" \
  --data "${DC_DATA}" \
  --failOnCVSS 7 \
  --enableExperimental \
  ${SUPPRESSION}
