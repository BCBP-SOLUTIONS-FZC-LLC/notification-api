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

import "context"

// Deleter removes an address from the account-level SES suppression list.
type Deleter interface {
	DeleteSuppressedDestination(ctx context.Context, address string) error
}

// NoopDeleter does nothing. Used until the AWS SDK dependency is added.
type NoopDeleter struct{}

func (NoopDeleter) DeleteSuppressedDestination(_ context.Context, _ string) error { return nil }
