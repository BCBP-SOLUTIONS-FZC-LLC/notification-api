// Package auditlog provides a best-effort HTTP client for the IAM Audit Log
// AL-5 service. All writes are fire-and-forget: failures are logged by the
// caller but never surfaced to the end user.
package auditlog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const (
	auditEntryPath = "/api/v1/internal/audit-entries"

	// EntryTypeSuppressionRemoved is the iam-audit-log taxonomy entry type for
	// O-3 DELETE. The IAM team must register this in their taxonomy before
	// notification-api's AL-5 call will be accepted (audit item 5).
	EntryTypeSuppressionRemoved = "email.suppression_removed"

	// callerRoleHeader and callerRoleValue identify this service to the IAM
	// audit log's RequireEntryWriterRole gate. Confirm the exact header name
	// with the IAM team (audit item 6 / router.go:114–116).
	callerRoleHeader = "X-Caller-Role"
	callerRoleValue  = "notification-system"

	idempotencyKeyHeader = "Idempotency-Key"

	defaultTimeout = 5 * time.Second
)

// Entry is the JSON body for POST /api/v1/internal/audit-entries.
// Schema must match iam-audit-log's AL-5 request shape.
type Entry struct {
	EntryType  string         `json:"entry_type"`
	ActorID    string         `json:"actor_id"`
	Subject    map[string]any `json:"subject"`
	OccurredAt time.Time      `json:"occurred_at"`
}

// Client is a lightweight HTTP client for the IAM Audit Log service.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// New returns an audit log Client. baseURL is cfg.AuditLogBaseURL, e.g.
// "http://iam-audit-log.iam.svc.cluster.local".
func New(baseURL string) *Client {
	return &Client{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: defaultTimeout},
	}
}

// WriteSettingsChanged posts a config.tenant_setting.changed entry to AL-5.
//
// Called by T-2 (PUT /api/v1/tenant/notification-settings) after a successful upsert.
// The actor is the tenant admin who made the change. On any error the caller logs
// a warning and returns 200 — audit log unavailability must never block the settings change.
func (c *Client) WriteSettingsChanged(ctx context.Context, actorID, tenantID string) error {
	entry := Entry{
		EntryType:  "config.tenant_setting.changed",
		ActorID:    actorID,
		Subject:    map[string]any{"tenant_id": tenantID},
		OccurredAt: time.Now().UTC(),
	}

	body, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("audit marshal: %w", err)
	}

	idemKey := uuid.NewSHA1(
		uuid.NameSpaceURL,
		[]byte(fmt.Sprintf("%s:%s:%d", actorID, tenantID, time.Now().Unix()/60)),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+auditEntryPath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("audit request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(callerRoleHeader, callerRoleValue)
	req.Header.Set(idempotencyKeyHeader, idemKey.String())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("audit http: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("audit log returned %d for config.tenant_setting.changed", resp.StatusCode)
	}
	return nil
}

// WriteSuppressionRemoved posts an email.suppression_removed entry to AL-5.
//
// Called by O-3 DELETE after a successful SuppressionRepo.Remove. The call is
// outside the RunInTx — same pattern as the T-2 settings audit (§5.4 T-2). On
// any error the caller logs a warning and returns 204 to the operator; the
// 204 must never be gated on audit success.
//
// Parameters:
//   - actorID    — the platform_operator's user UUID (from x-user-id header)
//   - addressHash — raw HMAC-SHA256 bytes from addr.Hasher.Email (never plaintext)
//   - reason      — the suppression reason ("hard_bounce"|"complaint"|"operator")
//     obtained from email_suppression_find before removal
func (c *Client) WriteSuppressionRemoved(
	ctx context.Context,
	actorID string,
	addressHash []byte,
	reason string,
) error {
	entry := Entry{
		EntryType: EntryTypeSuppressionRemoved,
		ActorID:   actorID,
		Subject: map[string]any{
			"address_hash": fmt.Sprintf("%x", addressHash),
			"reason":       reason,
		},
		OccurredAt: time.Now().UTC(),
	}

	body, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("audit marshal: %w", err)
	}

	// Idempotency key: UUID v5 from (actor + hash + 1-minute bucket).
	// Retries within the same minute are deduplicated by the IAM audit log.
	bucket := time.Now().Unix() / 60
	idemKey := uuid.NewSHA1(
		uuid.NameSpaceURL,
		[]byte(fmt.Sprintf("%s:%x:%d", actorID, addressHash, bucket)),
	)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+auditEntryPath,
		bytes.NewReader(body),
	)
	if err != nil {
		return fmt.Errorf("audit request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(callerRoleHeader, callerRoleValue)
	req.Header.Set(idempotencyKeyHeader, idemKey.String())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("audit http: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("audit log returned %d for %s", resp.StatusCode, EntryTypeSuppressionRemoved)
	}
	return nil
}
