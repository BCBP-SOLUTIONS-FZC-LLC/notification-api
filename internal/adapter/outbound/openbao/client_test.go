package openbao

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// splitPath — pure function tests (no network required)

func TestSplitPath_ValidPath_ReturnsMount(t *testing.T) {
	mount, sub, err := splitPath("notification/tenants/abc/slack")
	require.NoError(t, err)
	assert.Equal(t, "notification", mount)
	assert.Equal(t, "tenants/abc/slack", sub)
}

func TestSplitPath_TwoSegments_SplitsCorrectly(t *testing.T) {
	mount, sub, err := splitPath("secret/my-key")
	require.NoError(t, err)
	assert.Equal(t, "secret", mount)
	assert.Equal(t, "my-key", sub)
}

func TestSplitPath_NoSlash_ReturnsError(t *testing.T) {
	_, _, err := splitPath("invalidsingletoken")
	assert.Error(t, err, "path without slash must return an error")
}

func TestSplitPath_EmptyString_ReturnsError(t *testing.T) {
	_, _, err := splitPath("")
	assert.Error(t, err)
}

func TestSplitPath_LeadingSlash_SplitsCorrectly(t *testing.T) {
	// "/sub" → mount="" sub="sub"
	mount, sub, err := splitPath("/sub")
	require.NoError(t, err)
	assert.Equal(t, "", mount)
	assert.Equal(t, "sub", sub)
}

// New — constructor test (does not connect)
func TestNew_ValidAddress_ReturnsClient(t *testing.T) {
	// vault.NewClient succeeds even with unreachable addresses;
	// it only connects on the first actual request.
	c, err := New("http://127.0.0.1:8200", "test-token")
	require.NoError(t, err)
	assert.NotNil(t, c)
}
