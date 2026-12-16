#!/usr/bin/env bash
# Floci ready-hook — provisions the notification-api messaging topology.
# Runs automatically on container start via volume mount to
# /etc/floci/init/ready.d/
#
# Creates:
#   notification.events SNS topic  — outbox events published by notification-jobs
#   IAM audit-log SQS queues       — required by iam-audit-log to start
#   S3 bucket                      — iam-user-profile signature image storage

set -euo pipefail

AWS_REGION=ap-south-1
AWS_ACCOUNT=000000000000
MAX_RECEIVES=5

export AWS_DEFAULT_REGION="$AWS_REGION"
export AWS_REGION="$AWS_REGION"

queue_arn() { printf 'arn:aws:sqs:%s:%s:%s' "$AWS_REGION" "$AWS_ACCOUNT" "$1"; }

create_queue_with_dlq() {
  local queue="$1"
  local dlq="${queue}-dlq"
  aws sqs create-queue --queue-name "$dlq" >/dev/null
  local dlq_arn
  dlq_arn=$(queue_arn "$dlq")
  local attrs
  attrs=$(mktemp)
  cat > "$attrs" <<EOF
{
  "RedrivePolicy": "{\"deadLetterTargetArn\":\"${dlq_arn}\",\"maxReceiveCount\":\"${MAX_RECEIVES}\"}"
}
EOF
  aws sqs create-queue --queue-name "$queue" --attributes "file://$attrs" >/dev/null
  rm -f "$attrs"
}

# ── SNS topics ────────────────────────────────────────────────────────────────

# Produced by notification-jobs (outbox relay). Consumed by notification-router
# and Workflow Stream Gateway.
aws sns create-topic --name notification.events >/dev/null

# ── IAM audit-log SQS queues ──────────────────────────────────────────────────
# iam-audit-log reads from these queues (bus ingest path, 14 queues per LLD).
# notification-api uses only the AL-5 HTTP path; queues are needed so
# iam-audit-log starts cleanly.

for Q in iam-audit-q tenant-lifecycle-audit-q billing-audit-q usage-audit-q \
          iam-org-audit-q delegation-audit-q tender-audit-q workflow-audit-q \
          entitlements-audit-q catalog-audit-q realm-audit-q operator-audit-q \
          notification-audit-q platform-audit-q; do
  create_queue_with_dlq "$Q"
done

# ── S3 bucket ─────────────────────────────────────────────────────────────────
# iam-user-profile stores signature images here.
aws s3 mb s3://iam-user-profile-signatures --region "$AWS_REGION" >/dev/null || true

# ── Summary ───────────────────────────────────────────────────────────────────
topic_count=$(aws sns list-topics --query 'length(Topics)' --output text)
queue_count=$(aws sqs list-queues --query 'length(QueueUrls)' --output text)

echo "Floci init complete."
echo "  SNS topics:      ${topic_count} (expected 1)"
echo "  SQS queues+DLQs: ${queue_count} (expected 28 = 14 pairs)"
