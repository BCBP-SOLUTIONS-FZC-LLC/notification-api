// validator_gaps_test.go — closes coverage gaps in validator.go that are
// not covered by validator_test.go or validator_coverage_test.go.
//
// Gaps closed:
//  1. NewValidator — openIDConfigURLOverride non-empty branch (line 49).
//  2. ValidateToken — getKey returns error propagates to "key lookup:" (line 76).
//  3. ValidateToken — keyFunc "unexpected alg" branch (line 82): documented as
//     effectively dead code under current jwt.Parse options (WithValidMethods).
//  4. getKey — refreshKeys fails → "refresh JWKS:" error (line 108).
//  5. refreshKeys — fetchJWKSURI fails first → error returned (line 125).
//  6. refreshKeys — http.NewRequestWithContext fails on JWKS URI (line 130).
//  7. refreshKeys — RSA key with invalid base64 n/e is silently skipped (line 157).
//  8. fetchJWKSURI — http.NewRequestWithContext fails (line 173).
package botframework

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── BRANCH 1: NewValidator — openIDConfigURLOverride non-empty ──────────────

func TestNewValidator_Override_SetsCustomURL(t *testing.T) {
	customURL := "http://mock-openid-server.example.com/openid"
	v := NewValidator("bot-app-id", customURL)
	assert.Equal(t, customURL, v.openIDConfigURL,
		"non-empty override must set openIDConfigURL to the custom value")
	assert.NotEqual(t, defaultOpenIDConfigURL, v.openIDConfigURL)
}

// ─── BRANCH 2: ValidateToken — getKey returns error → "key lookup:" ──────────

// Covers line 76: `return fmt.Errorf("key lookup: %w", err)`.
// We build a valid RS256 JWT with kid="ghost" and set up a mock JWKS server
// whose JWKS only contains kid="known-kid". getKey refreshes, fails to find
// "ghost", and the error propagates through ValidateToken.
func TestValidateToken_KidNotFoundAfterRefresh_ReturnsKeyLookupError(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	const ghostKid = "ghost-kid"
	const knownKid = "known-kid"

	// JWKS only has "known-kid", not "ghost-kid".
	jwksBytes, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"kid": knownKid,
				"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaKey.PublicKey.E)).Bytes()),
			},
		},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "jwks") {
			_, _ = w.Write(jwksBytes)
		} else {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"jwks_uri": "http://" + r.Host + "/jwks",
			})
		}
	}))
	defer srv.Close()

	// Build a JWT signed with rsaKey and kid="ghost-kid".
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": expectedIssuer,
		"aud": jwt.ClaimStrings{"bot-app"},
		"exp": jwt.NewNumericDate(time.Now().Add(time.Hour)),
		"iat": jwt.NewNumericDate(time.Now().Add(-time.Second)),
	})
	token.Header["kid"] = ghostKid
	tokenStr, err := token.SignedString(rsaKey)
	require.NoError(t, err)

	v := NewValidator("bot-app", "")
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}
	// Ensure cache is empty so getKey calls refreshKeys.
	v.mu.Lock()
	v.keys = make(map[string]*rsa.PublicKey)
	v.fetchedAt = time.Time{}
	v.mu.Unlock()

	verr := v.ValidateToken(context.Background(), tokenStr)
	require.Error(t, verr)
	assert.Contains(t, verr.Error(), "key lookup",
		"error must propagate through ValidateToken as 'key lookup: ...'")
	assert.Contains(t, verr.Error(), ghostKid)
}

// ─── BRANCH 3: ValidateToken — keyFunc "unexpected alg" ─────────────────────

// This branch is effectively dead code: WithValidMethods(["RS256"]) in jwt.Parse
// rejects non-RS256 tokens before the keyFunc runs (the JWT library checks
// token.Method.Alg() against the allowed list first). It is documented here as
// a known defensive branch that cannot be unit-tested without internal access
// to the keyFunc closure. See validator_coverage_test.go COV-VT-03 for the
// closest test that exercises the HS256 rejection path.
func TestValidateToken_UnexpectedAlg_IsDeadCode(t *testing.T) {
	t.Skip("ValidateToken keyFunc 'unexpected alg' branch (line 82) is effectively dead: " +
		"jwt.Parse WithValidMethods([RS256]) rejects non-RS256 tokens before keyFunc runs. " +
		"Cannot be unit-tested without direct keyFunc injection.")
}

// ─── BRANCH 4: getKey — refreshKeys fails → "refresh JWKS:" error ───────────

// Covers line 108: `return nil, fmt.Errorf("refresh JWKS: %w", err)`.
// We configure the validator with a transport that abruptly closes the connection
// when the OpenID config is fetched, so fetchJWKSURI fails → refreshKeys fails
// → getKey wraps in "refresh JWKS:".
func TestGetKey_RefreshKeysFails_ReturnsRefreshJWKSError(t *testing.T) {
	v := NewValidator("bot-app", "")
	// Transport that returns an error for every request.
	v.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp: connection refused")
		}),
	}
	// Ensure cache is empty so getKey will call refreshKeys.
	v.mu.Lock()
	v.keys = make(map[string]*rsa.PublicKey)
	v.fetchedAt = time.Time{}
	v.mu.Unlock()

	_, err := v.getKey(context.Background(), "some-kid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refresh JWKS",
		"getKey must wrap refreshKeys error with 'refresh JWKS:'")
}

// ─── BRANCH 5: refreshKeys — fetchJWKSURI fails → error returned ─────────────

// Covers line 125: first `return err` after `if err := v.fetchJWKSURI(ctx); err != nil`.
// Different from the existing COV-FJ-01 test which calls fetchJWKSURI directly —
// this test calls refreshKeys() and verifies the error from fetchJWKSURI propagates.
func TestRefreshKeys_FetchJWKSURIFails_ReturnsError(t *testing.T) {
	v := NewValidator("bot-app", "")
	// Transport always fails → fetchJWKSURI will error → refreshKeys must return that error.
	v.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("network unreachable")
		}),
	}

	err := v.refreshKeys(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network unreachable",
		"refreshKeys must propagate fetchJWKSURI errors")
}

// ─── BRANCH 6: refreshKeys — http.NewRequestWithContext fails on JWKS URI ────

// Covers line 130: `return err` after `http.NewRequestWithContext` for the JWKS URL.
// We inject a malformed JWKS URI (containing a control character) via the
// OpenID config response, so fetchJWKSURI succeeds but the JWKS request
// construction fails.
func TestRefreshKeys_MalformedJWKSURI_NewRequestFails(t *testing.T) {
	// A URL containing a null byte triggers request construction failure.
	malformedJWKSURI := "http://host\x00invalid/jwks"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Serve a valid OpenID config pointing to a malformed JWKS URI.
		_ = json.NewEncoder(w).Encode(map[string]string{
			"jwks_uri": malformedJWKSURI,
		})
	}))
	defer srv.Close()

	v := NewValidator("bot-app", "")
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}

	err := v.refreshKeys(context.Background())
	// fetchJWKSURI succeeds (returns the malformed URI string without validating it),
	// then http.NewRequestWithContext(ctx, GET, malformedJWKSURI, nil) fails.
	require.Error(t, err)
}

// ─── BRANCH 7: refreshKeys — RSA key with invalid base64 → silently skipped ──

// Covers line 157: `continue` inside the key-loop `if err != nil` branch.
// A JWKS with one valid RSA key and one RSA key with invalid base64 "n" field.
// The bad key must be silently skipped (no error from refreshKeys); only the
// valid key must appear in v.keys.
func TestRefreshKeys_InvalidBase64RSAKey_IsSkipped(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	const validKid = "valid-kid"
	const badKid = "bad-base64-kid"

	jwksBytes, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"kid": validKid,
				"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaKey.PublicKey.E)).Bytes()),
			},
			{
				"kty": "RSA",
				"kid": badKid,
				"n":   "!!!invalid-base64!!!", // triggers rsaPublicKeyFromJWK error
				"e":   "AQAB",
			},
		},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "jwks") {
			_, _ = w.Write(jwksBytes)
		} else {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"jwks_uri": "http://" + r.Host + "/jwks",
			})
		}
	}))
	defer srv.Close()

	v := NewValidator("bot-app", "")
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}

	err = v.refreshKeys(context.Background())
	require.NoError(t, err, "invalid base64 key must be silently skipped (no error from refreshKeys)")

	v.mu.RLock()
	_, badPresent := v.keys[badKid]
	_, goodPresent := v.keys[validKid]
	v.mu.RUnlock()

	assert.False(t, badPresent, "RSA key with invalid base64 must be skipped (not in cache)")
	assert.True(t, goodPresent, "valid RSA key must be present in cache")
}

// ─── BRANCH 8: fetchJWKSURI — http.NewRequestWithContext fails ───────────────

// Covers line 173: `return "", err` when v.openIDConfigURL is syntactically invalid.
// A URL containing a null byte causes net/url.Parse failure inside NewRequestWithContext.
func TestFetchJWKSURI_MalformedOpenIDConfigURL_NewRequestFails(t *testing.T) {
	// Use the override to inject a malformed URL as v.openIDConfigURL.
	malformedURL := "http://host\x00bad/openid"
	v := NewValidator("bot-app", malformedURL)

	_, err := v.fetchJWKSURI(context.Background())
	require.Error(t, err,
		"malformed openIDConfigURL must cause NewRequestWithContext to fail")
	// The error should NOT contain "connection refused" (which would mean the
	// transport was actually called, not the request constructor).
	assert.NotContains(t, err.Error(), "connection refused")
}
