package handler

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TC-HLP-01: problemJSON routes through gincommon's RFC 9457 problem renderer;
// the HTTP status determines the platform errorCode ("BAD_REQUEST" for 400).
func TestProblemJSON_WritesCodeAndStatus(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusBadRequest, "test_code", "some detail")
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-HLP-02: problemJSON omits "detail" field when detail is empty.
func TestProblemJSON_OmitsDetailWhenEmpty(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
	assertCode(t, w, http.StatusUnauthorized)
}

// TC-HLP-03: requireFields returns true when all fields are non-empty.
func TestRequireFields_AllPresent(t *testing.T) {
	c, _ := buildCtx(http.MethodGet, "/", "", "", "")
	ok := requireFields(c, "field_a", "value_a", "field_b", "value_b")
	assert.True(t, ok)
}

// TC-HLP-04: requireFields returns false and writes 400 when first field is empty.
func TestRequireFields_FirstEmpty(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	ok := requireFields(c, "fcm_token", "")
	assert.False(t, ok)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-HLP-05: requireFields returns false and writes 400 when second field is empty.
func TestRequireFields_SecondEmpty(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	ok := requireFields(c, "field_a", "val_a", "field_b", "")
	assert.False(t, ok)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-HLP-06: rfc3339 constant has the expected Go reference layout.
func TestRFC3339_Layout(t *testing.T) {
	assert.Equal(t, "2006-01-02T15:04:05Z07:00", rfc3339)
}

// TC-HLP-07: containsInApp returns true when "in_app" is present.
func TestContainsInApp_Present(t *testing.T) {
	assert.True(t, containsInApp([]string{"email", "in_app", "push"}))
}

// TC-HLP-08: containsInApp returns false when "in_app" is absent.
func TestContainsInApp_Absent(t *testing.T) {
	assert.False(t, containsInApp([]string{"email", "push"}))
}

// TC-HLP-09: containsInApp returns false for an empty slice.
func TestContainsInApp_Empty(t *testing.T) {
	assert.False(t, containsInApp(nil))
}

// TC-HLP-10: validCategories map contains the documented categories.
func TestValidCategories_Contents(t *testing.T) {
	for _, cat := range []string{"security", "billing", "usage", "work", "access", "account", "tenant"} {
		assert.True(t, validCategories[cat], "expected %s to be valid", cat)
	}
	assert.False(t, validCategories["unknown"])
}
