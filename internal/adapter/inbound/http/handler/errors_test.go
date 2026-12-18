package handler

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TC-ERR-01: errCode returns a codeErr with the expected code string.
func TestErrCode_ReturnsCodeErr(t *testing.T) {
	err := errCode("some_code")
	assert.EqualError(t, err, "some_code")
}

// TC-ERR-02: isErrCode matches the exact code.
func TestIsErrCode_Match(t *testing.T) {
	err := errCode("not_found")
	assert.True(t, isErrCode(err, "not_found"))
}

// TC-ERR-03: isErrCode returns false for a different code.
func TestIsErrCode_Mismatch(t *testing.T) {
	err := errCode("not_found")
	assert.False(t, isErrCode(err, "other_code"))
}

// TC-ERR-04: isErrCode returns false for a plain (non-codeErr) error.
func TestIsErrCode_PlainError(t *testing.T) {
	err := errors.New("not_found")
	assert.False(t, isErrCode(err, "not_found"))
}

// TC-ERR-05: isErrCode returns false for nil error.
func TestIsErrCode_Nil(t *testing.T) {
	assert.False(t, isErrCode(nil, "any"))
}

// TC-ERR-06: codeErr.Error() returns the code string.
func TestCodeErr_Error(t *testing.T) {
	e := codeErr{code: "version_conflict"}
	assert.Equal(t, "version_conflict", e.Error())
}
