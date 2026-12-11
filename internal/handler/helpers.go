package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

const rfc3339 = "2006-01-02T15:04:05Z07:00"

// problemJSON writes an RFC 9457-shaped application/problem+json error response.
// Uses gin's AbortWithStatusJSON directly since gincommon.AbortWithProblem takes
// a *problem.Error, not (status, code, detail) arguments.
func problemJSON(c *gin.Context, status int, code, detail string) {
	body := gin.H{
		"status": status,
		"code":   code,
	}
	if detail != "" {
		body["detail"] = detail
	}
	c.Header("Content-Type", "application/problem+json")
	c.AbortWithStatusJSON(status, body)
}

// requireFields returns true if all provided values are non-empty.
// If any are empty, it writes a 400 missing_field response and returns false.
func requireFields(c *gin.Context, pairs ...string) bool {
	for i := 0; i < len(pairs)-1; i += 2 {
		fieldName, fieldValue := pairs[i], pairs[i+1]
		if fieldValue == "" {
			problemJSON(c, http.StatusBadRequest, "missing_field", fieldName+" is required")
			return false
		}
	}
	return true
}
