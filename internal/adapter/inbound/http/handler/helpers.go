package handler

import (
	"fmt"
	"net/http"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
	"github.com/gin-gonic/gin"
)

const rfc3339 = "2006-01-02T15:04:05Z07:00"

// notificationAPIUpstreamUnavailable is the problem type for upstream dependency
// failures (Slack OAuth, OpenBao KV) caused by an external service. HTTP 502.
var notificationAPIUpstreamUnavailable = problem.MustType(
	"notification-api", "upstream-unavailable",
	"Upstream Service Unavailable", http.StatusBadGateway,
	"UPSTREAM_UNAVAILABLE",
)

// problemJSON routes every error response through gincommon's RFC 9457 problem
// renderer (AbortWithProblem). The response includes traceId, instance and
// tenantId added by the middleware stack. For HTTP 500 the detail is never
// forwarded to the client to prevent information leakage.
func problemJSON(c *gin.Context, status int, code, detail string) {
	var pe *problem.Error
	switch status {
	case http.StatusBadRequest:
		pe = problem.NewBadRequestError(detail)
	case http.StatusUnauthorized:
		pe = problem.NewUnauthorizedError(detail)
	case http.StatusForbidden:
		pe = problem.NewForbiddenError(detail)
	case http.StatusNotFound:
		pe = problem.NewNotFoundError(detail)
	case http.StatusConflict:
		pe = problem.NewConflictError(detail)
	case http.StatusRequestEntityTooLarge:
		pe = problem.NewError(problem.TypePayloadTooLarge, detail)
	case http.StatusBadGateway:
		pe = problem.NewError(notificationAPIUpstreamUnavailable, detail)
	case http.StatusServiceUnavailable:
		pe = problem.NewServiceUnavailableError(detail)
	default:
		// 500 and unclassified: cause is logged server-side; detail is never sent.
		pe = problem.NewInternalError(fmt.Errorf("%s: %s", code, detail))
	}
	// Carry the caller-supplied application error code as an RFC 9457 extension
	// member ("appCode") so clients can distinguish sub-errors within the same
	// HTTP status (e.g. "already_installed" vs "version_conflict", both 409).
	// The standard "errorCode" field keeps the platform type code (CONFLICT,
	// BAD_REQUEST, …) for clients that rely on the stable platform vocabulary.
	// Skip for 500: the cause is logged server-side only; detail is never sent.
	if code != "" && status != http.StatusInternalServerError {
		pe = pe.WithExtension("appCode", code)
	}
	gincommon.AbortWithProblem(c, pe)
}

// bindJSON wraps gincommon.ShouldBindJSON and routes bind errors through
// gincommon.AbortWithProblem. Returns false if binding failed (response already written).
func bindJSON(c *gin.Context, v any) bool {
	if err := gincommon.ShouldBindJSON(c, v); err != nil {
		gincommon.AbortWithProblem(c, err)
		return false
	}
	return true
}

// requireFields returns true if all provided values are non-empty.
// pairs are (fieldName, fieldValue) alternating. If any value is empty,
// writes a 400 problem response and returns false.
func requireFields(c *gin.Context, pairs ...string) bool {
	if len(pairs)%2 != 0 {
		// Programmer error: pairs must be even-length alternating (fieldName, fieldValue).
		panic("requireFields: pairs must have an even number of elements")
	}
	for i := 0; i < len(pairs)-1; i += 2 {
		fieldName, fieldValue := pairs[i], pairs[i+1]
		if fieldValue == "" {
			problemJSON(c, http.StatusBadRequest, "missing_field", fieldName+" is required")
			return false
		}
	}
	return true
}
