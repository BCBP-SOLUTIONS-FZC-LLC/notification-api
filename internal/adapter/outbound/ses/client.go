// Package ses provides a best-effort client for the Amazon SES v2 account-level
// suppression list. The API calls this after a successful email_suppression_remove
// (O-3 DELETE) to keep the SES account list in sync with the authoritative
// email_suppressions table in notification-common.
//
// To wire a real SES v2 client, add github.com/aws/aws-sdk-go-v2/service/sesv2 to
// go.mod and replace NoopDeleter with:
//
//	type realDeleter struct{ client *sesv2.Client }
//	func (r *realDeleter) DeleteSuppressedDestination(ctx context.Context, address string) error {
//	    _, err := r.client.DeleteSuppressedDestination(ctx,
//	        &sesv2.DeleteSuppressedDestinationInput{EmailAddress: &address})
//	    return err
//	}
package ses

import (
	"context"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
)

// Deleter removes an address from the account-level SES suppression list.
type Deleter interface {
	DeleteSuppressedDestination(ctx context.Context, address string) error
}

// NoopDeleter is a stub used until the AWS SDK dependency is wired.
// It logs a structured WARN on every call so the gap is visible in the JSON
// log pipeline and monitoring dashboards — an operator who removes a suppression
// via O-3 DELETE will NOT see the removal take effect at the SES layer until
// the real client is wired (see package doc for the implementation template).
type NoopDeleter struct{}

func (NoopDeleter) DeleteSuppressedDestination(ctx context.Context, _ string) error {
	logger.FromContext(ctx).Warn(
		"ses: NoopDeleter called — SES suppression not removed (TODO: wire real SES v2 client, see ses/client.go)",
		nil,
	)
	return nil
}
