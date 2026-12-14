package unit

import (
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ─── repo.DefaultAllowedChannels ───────────────────────────────────────────────────

func TestDefaultAllowedChannels_ContainsFiveItems(t *testing.T) {
	assert.Len(t, repo.DefaultAllowedChannels, 5)
}

func TestDefaultAllowedChannels_ContainsEmail(t *testing.T) {
	assert.Contains(t, repo.DefaultAllowedChannels, "email")
}

func TestDefaultAllowedChannels_ContainsInApp(t *testing.T) {
	assert.Contains(t, repo.DefaultAllowedChannels, "in_app")
}

func TestDefaultAllowedChannels_ContainsPush(t *testing.T) {
	assert.Contains(t, repo.DefaultAllowedChannels, "push")
}

func TestDefaultAllowedChannels_ContainsSlack(t *testing.T) {
	assert.Contains(t, repo.DefaultAllowedChannels, "slack")
}

func TestDefaultAllowedChannels_ContainsTeams(t *testing.T) {
	assert.Contains(t, repo.DefaultAllowedChannels, "teams")
}

func TestDefaultAllowedChannels_InAppAlwaysPresent(t *testing.T) {
	found := false
	for _, ch := range repo.DefaultAllowedChannels {
		if ch == "in_app" {
			found = true
			break
		}
	}
	assert.True(t, found, "in_app must always be present in repo.DefaultAllowedChannels")
}
