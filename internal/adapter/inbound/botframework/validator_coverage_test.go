// validator_coverage_test.go — targeted tests for branches not covered by
// validator_test.go, exercising specific code paths in ValidateToken, getKey,
// refreshKeys, and fetchJWKSURI.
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

// ── ValidateToken ──────────────────────────────────────────────────────────

// COV-VT-01: JWT with no "kid" header → "missing kid header" error.
// The token is structurally valid JWT but lacks the "kid" header field.
func TestValidateToken_NoKidHeader_ReturnsMissingKidError(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	// Build a JWT that has no "kid" in the header.
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": expectedIssuer,
		"aud": jwt.ClaimStrings{"some-bot"},
		"exp": jwt.NewNumericDate(time.Now().Add(time.Hour)),
		"iat": jwt.NewNumericDate(time.Now().Add(-time.Second)),
		"nbf": jwt.NewNumericDate(time.Now().Add(-time.Second)),
	})
	// Deliberately do NOT set token.Header["kid"] — the default RS256 header has no kid.
	tokenStr, err := token.SignedString(privateKey)
	require.NoError(t, err)

	v := NewValidator("some-bot", "")
	verr := v.ValidateToken(context.Background(), tokenStr)
	require.Error(t, verr)
	assert.Contains(t, verr.Error(), "missing kid header",
		"missing kid should produce the 'missing kid header' error")
}

// COV-VT-02: Completely unparseable token string → "parse: ..." error.
// A string that is not valid base64-encoded JWT structure triggers
// jwt.NewParser().ParseUnverified to return an error.
func TestValidateToken_UnparseableToken_ReturnsParseError(t *testing.T) {
	v := NewValidator("any-bot", "")
	// A single word with no dot-separated parts cannot be a JWT.
	err := v.ValidateToken(context.Background(), "this-is-not-a-jwt-at-all")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse:",
		"unparseable token must surface a 'parse: ...' error")
}

// COV-VT-03: JWT uses HS256 (symmetric) → ValidateToken returns an error.
// jwt.Parse with WithValidMethods([]string{"RS256"}) rejects HS256 tokens
// before the keyFunc runs (the "signing method HS256 is invalid" check in the
// parser fires first). The keyFunc "unexpected alg" branch is a defensive layer
// for future algorithm negotiation; both paths produce an error on HS256 tokens.
func TestValidateToken_HS256Method_ReturnsError(t *testing.T) {
	const kid = "hs256-key-id"
	const botAppID = "bot-app"
	const hmacSecret = "super-secret-key"

	// Build an HS256-signed JWT with a kid header.
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": expectedIssuer,
		"aud": jwt.ClaimStrings{botAppID},
		"exp": jwt.NewNumericDate(time.Now().Add(time.Hour)),
		"iat": jwt.NewNumericDate(time.Now().Add(-time.Second)),
		"nbf": jwt.NewNumericDate(time.Now().Add(-time.Second)),
	})
	token.Header["kid"] = kid
	tokenStr, err := token.SignedString([]byte(hmacSecret))
	require.NoError(t, err)

	// Pre-load an RSA key so getKey succeeds without network calls.
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	v := NewValidator(botAppID, "")
	v.mu.Lock()
	v.keys[kid] = &rsaKey.PublicKey
	v.fetchedAt = time.Now()
	v.mu.Unlock()

	// WithValidMethods(RS256) in jwt.Parse rejects HS256 before keyFunc runs:
	// "signing method HS256 is invalid". Either way, an error is returned.
	verr := v.ValidateToken(context.Background(), tokenStr)
	require.Error(t, verr, "HS256-signed token must be rejected")
	// The error message originates from the JWT library's algorithm validation.
	assert.Contains(t, verr.Error(), "HS256",
		"error must reference the rejected algorithm")
}

// ── getKey ─────────────────────────────────────────────────────────────────

// COV-GK-01: key IS in cache and NOT expired → returns cached key WITHOUT
// calling refreshKeys (cache-hit early return: ok && !expired).
func TestGetKey_CacheHit_NotExpired_ReturnsWithoutRefresh(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	const kid = "cached-key-id"

	// Pre-populate the cache with a fresh key.
	v := NewValidator("bot-app", "")
	v.mu.Lock()
	v.keys[kid] = &rsaKey.PublicKey
	v.fetchedAt = time.Now() // not expired (< 1h ago)
	v.mu.Unlock()

	// Attach a transport that fails on any network request so we can detect
	// whether refreshKeys was called.
	callCount := 0
	v.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		callCount++
		return nil, errors.New("should not be called: cache hit must not refresh")
	})}

	got, err := v.getKey(context.Background(), kid)
	require.NoError(t, err)
	assert.Equal(t, &rsaKey.PublicKey, got, "must return the cached key")
	assert.Equal(t, 0, callCount, "cache hit must not trigger any HTTP call")
}

// COV-GK-02: after refresh, the requested kid is still not in the JWKS
// → "kid %q not found in JWKS" error.
func TestGetKey_KidNotFoundAfterRefresh_ReturnsNotFoundError(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	const knownKid = "known-key"
	const unknownKid = "ghost-key" // not in JWKS

	jwksBytes := buildJWKSForCoverage(knownKid, &rsaKey.PublicKey)

	// Mock server: openid config → JWKS URI → JWKS (which only has knownKid).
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
	v.httpClient = srv.Client()
	// Override the openid config URL by using a custom transport that rewrites
	// the request to the test server.
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}
	// Cache is empty → getKey will call refreshKeys.
	_, verr := v.getKey(context.Background(), unknownKid)
	require.Error(t, verr)
	assert.Contains(t, verr.Error(), "ghost-key",
		"must include the missing kid in the error message")
	assert.Contains(t, verr.Error(), "not found in JWKS")
}

// ── refreshKeys ────────────────────────────────────────────────────────────

// COV-RK-01: HTTP client returns an error when fetching the JWKS URI
// → refreshKeys returns an error (the second HTTP call fails).
func TestRefreshKeys_JWKSFetchError_ReturnsError(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwksBytes := buildJWKSForCoverage("kid1", &rsaKey.PublicKey)
	_ = jwksBytes

	// Mock: openid config succeeds; JWKS fetch fails.
	callNum := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callNum++
		if callNum == 1 {
			// First call: openid config
			_ = json.NewEncoder(w).Encode(map[string]string{
				"jwks_uri": "http://" + r.Host + "/jwks",
			})
		} else {
			// Second call: JWKS — fail with 500.
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	v := NewValidator("bot-app", "")
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}

	// refreshKeys should not return an error on HTTP 500 per se — the JSON decode
	// of the error body will produce an empty JWKS, which is valid but empty.
	// To trigger a true transport error on the second call, we use a handler that
	// panics and closes the connection.
	callNum2 := 0
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callNum2++
		if callNum2 == 1 {
			// openid config: points to srv2's /jwks
			_ = json.NewEncoder(w).Encode(map[string]string{
				"jwks_uri": "http://" + r.Host + "/jwks",
			})
		} else {
			// Close connection abruptly to simulate network error on JWKS fetch.
			hijack, ok := w.(http.Hijacker)
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			conn, _, _ := hijack.Hijack()
			_ = conn.Close()
		}
	}))
	defer srv2.Close()

	v2 := NewValidator("bot-app", "")
	v2.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv2.Client().Transport, host: srv2.URL},
	}

	err = v2.refreshKeys(context.Background())
	assert.Error(t, err, "abrupt connection close during JWKS fetch must return an error")
}

// COV-RK-02: JWKS response contains a non-RSA key (kty != "RSA") → that key
// is silently skipped; the cache is populated with only RSA keys.
func TestRefreshKeys_NonRSAKey_IsSkipped(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	const rsaKid = "rsa-kid"
	const ecKid = "ec-kid"

	// JWKS with one RSA key and one EC key.
	jwksBytes, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "EC", // non-RSA — must be skipped
				"kid": ecKid,
				"crv": "P-256",
				"x":   "some-ec-x",
				"y":   "some-ec-y",
			},
			{
				"kty": "RSA",
				"kid": rsaKid,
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

	v := NewValidator("bot-app", "")
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}

	err = v.refreshKeys(context.Background())
	require.NoError(t, err, "refreshKeys with mixed key types must not error")

	v.mu.RLock()
	_, ecPresent := v.keys[ecKid]
	_, rsaPresent := v.keys[rsaKid]
	v.mu.RUnlock()

	assert.False(t, ecPresent, "EC key must be skipped (kty != 'RSA')")
	assert.True(t, rsaPresent, "RSA key must be present in cache")
}

// COV-RK-03: JWKS response body contains invalid JSON → refreshKeys returns an error.
func TestRefreshKeys_InvalidJWKSJSON_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "jwks") {
			// Intentionally malformed JSON.
			_, _ = w.Write([]byte(`{"keys": [not valid json`))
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

	err := v.refreshKeys(context.Background())
	assert.Error(t, err, "malformed JWKS JSON must cause refreshKeys to return an error")
}

// ── fetchJWKSURI ───────────────────────────────────────────────────────────

// COV-FJ-01: HTTP transport error when fetching the OpenID config
// → fetchJWKSURI returns an error.
func TestFetchJWKSURI_TransportError_ReturnsError(t *testing.T) {
	v := NewValidator("bot-app", "")
	// Transport always returns a network-level error.
	v.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp: connection refused")
		}),
	}
	_, err := v.fetchJWKSURI(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connection refused")
}

// COV-FJ-02: OpenID config response body is valid JSON but jwks_uri is empty
// → fetchJWKSURI returns "empty jwks_uri..." error.
// (This duplicates TestFetchJWKSURI_EmptyJWKSURI_ReturnsError in validator_test.go
// but uses an httptest.Server to verify the exact code path with real HTTP.)
func TestFetchJWKSURI_EmptyJWKSURIFromServer_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"jwks_uri": ""})
	}))
	defer srv.Close()

	v := NewValidator("bot-app", "")
	v.httpClient = &http.Client{
		Transport: rewriteHostTransport{base: srv.Client().Transport, host: srv.URL},
	}

	_, err := v.fetchJWKSURI(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty jwks_uri")
}

// ── helpers ────────────────────────────────────────────────────────────────

// roundTripFunc is an http.RoundTripper adapter around a function.
type roundTripFunc func(r *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// rewriteHostTransport rewrites all outgoing requests to point at the given
// test server host, allowing the validator to call openIDConfigURL
// (a hardcoded prod URL) but actually hit the local test server.
type rewriteHostTransport struct {
	base http.RoundTripper
	host string // e.g. "http://127.0.0.1:PORT"
}

func (t rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	// Replace scheme+host while keeping path+query intact.
	parts := strings.SplitN(t.host, "://", 2)
	if len(parts) == 2 {
		clone.URL.Scheme = parts[0]
		clone.URL.Host = parts[1]
	}
	transport := t.base
	if transport == nil {
		transport = http.DefaultTransport
	}
	return transport.RoundTrip(clone)
}

// buildJWKSForCoverage builds a minimal JWKS JSON payload with one RSA key.
func buildJWKSForCoverage(kid string, pub *rsa.PublicKey) []byte {
	j, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"kid": kid,
				"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			},
		},
	})
	return j
}
