package repo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// ─── DefaultAllowedChannels ───────────────────────────────────────────────────

func TestDefaultAllowedChannels_ContainsFiveItems(t *testing.T) {
	assert.Len(t, DefaultAllowedChannels, 5)
}

func TestDefaultAllowedChannels_ContainsEmail(t *testing.T) {
	assert.Contains(t, DefaultAllowedChannels, "email")
}

func TestDefaultAllowedChannels_ContainsInApp(t *testing.T) {
	assert.Contains(t, DefaultAllowedChannels, "in_app")
}

func TestDefaultAllowedChannels_ContainsPush(t *testing.T) {
	assert.Contains(t, DefaultAllowedChannels, "push")
}

func TestDefaultAllowedChannels_ContainsSlack(t *testing.T) {
	assert.Contains(t, DefaultAllowedChannels, "slack")
}

func TestDefaultAllowedChannels_ContainsTeams(t *testing.T) {
	assert.Contains(t, DefaultAllowedChannels, "teams")
}

func TestDefaultAllowedChannels_InAppAlwaysPresent(t *testing.T) {
	found := false
	for _, ch := range DefaultAllowedChannels {
		if ch == "in_app" {
			found = true
			break
		}
	}
	assert.True(t, found, "in_app must always be present in DefaultAllowedChannels")
}
