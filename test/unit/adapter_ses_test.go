package unit

import (
	"context"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/ses"
	"github.com/stretchr/testify/assert"
)

// NoopDeleter always returns nil — it's the stub until a real SES client is wired.
func TestNoopDeleter_DeleteSuppressedDestination_ReturnsNil(t *testing.T) {
	var d ses.Deleter = ses.NoopDeleter{}
	err := d.DeleteSuppressedDestination(context.Background(), "user@example.com")
	assert.NoError(t, err, "NoopDeleter must always return nil")
}

func TestNoopDeleter_SatisfiesInterface(t *testing.T) {
	var _ ses.Deleter = ses.NoopDeleter{}
}
