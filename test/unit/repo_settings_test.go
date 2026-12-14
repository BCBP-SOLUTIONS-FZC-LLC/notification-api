package unit

import (
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ─── domain.DefaultAllowedChannels ───────────────────────────────────────────────────

func TestDefaultAllowedChannels_ContainsFiveItems(t *testing.T) {
	assert.Len(t, domain.DefaultAllowedChannels, 5)
}

func TestDefaultAllowedChannels_ContainsEmail(t *testing.T) {
	assert.Contains(t, domain.DefaultAllowedChannels, "email")
}

func TestDefaultAllowedChannels_ContainsInApp(t *testing.T) {
	assert.Contains(t, domain.DefaultAllowedChannels, "in_app")
}

func TestDefaultAllowedChannels_ContainsPush(t *testing.T) {
	assert.Contains(t, domain.DefaultAllowedChannels, "push")
}

func TestDefaultAllowedChannels_ContainsSlack(t *testing.T) {
	assert.Contains(t, domain.DefaultAllowedChannels, "slack")
}

func TestDefaultAllowedChannels_ContainsTeams(t *testing.T) {
	assert.Contains(t, domain.DefaultAllowedChannels, "teams")
}

func TestDefaultAllowedChannels_InAppAlwaysPresent(t *testing.T) {
	found := false
	for _, ch := range domain.DefaultAllowedChannels {
		if ch == "in_app" {
			found = true
			break
		}
	}
	assert.True(t, found, "in_app must always be present in domain.DefaultAllowedChannels")
}
