// Package botframework validates Microsoft Bot Framework JWTs.
// Used by CB-2 (POST /hooks/teams/messages) to authenticate Teams activity payloads.
//
// Validation flow per Microsoft Bot Framework documentation:
//  1. Fetch OpenID config → get JWKS URI.
//  2. Fetch and cache JWKS keys (TTL 1 h).
//  3. Parse JWT, look up signing key by kid, verify RS256 signature.
//  4. Validate claims: iss, aud (bot app ID), exp, nbf.
package botframework

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	defaultOpenIDConfigURL = "https://login.botframework.com/v1/.well-known/openidconfiguration"
	expectedIssuer         = "https://api.botframework.com"
	keysCacheTTL           = time.Hour
	httpTimeout            = 10 * time.Second
)

// Validator authenticates Bot Framework JWTs from the Authorization header.
// Keys are fetched on demand and cached for 1 hour.
type Validator struct {
	botAppID        string
	openIDConfigURL string // overridable for local mock testing
	mu              sync.RWMutex
	keys            map[string]*rsa.PublicKey
	fetchedAt       time.Time
	httpClient      *http.Client
}

// NewValidator returns a Validator for the given bot app ID.
// openIDConfigURLOverride is optional — when empty the real Bot Framework
// OpenID config URL is used. Set it to a Mockoon/WireMock URL for local testing.
func NewValidator(botAppID, openIDConfigURLOverride string) *Validator {
	url := defaultOpenIDConfigURL
	if openIDConfigURLOverride != "" {
		url = openIDConfigURLOverride
	}
	return &Validator{
		botAppID:        botAppID,
		openIDConfigURL: url,
		keys:            make(map[string]*rsa.PublicKey),
		httpClient:      &http.Client{Timeout: httpTimeout},
	}
}

// ValidateToken parses and validates a Bot Framework bearer token.
// Returns nil when the token is valid; a descriptive error otherwise.
// The caller (teamscallback.go) maps errors to 401 invalid_token.
func (v *Validator) ValidateToken(ctx context.Context, tokenString string) error {
	// Parse without verifying to extract the kid header field.
	unverified, _, err := jwt.NewParser().ParseUnverified(tokenString, jwt.MapClaims{})
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}

	kid, _ := unverified.Header["kid"].(string)
	if kid == "" {
		return fmt.Errorf("missing kid header")
	}

	key, err := v.getKey(ctx, kid)
	if err != nil {
		return fmt.Errorf("key lookup: %w", err)
	}

	_, err = jwt.Parse(tokenString,
		func(token *jwt.Token) (any, error) {
			if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
				return nil, fmt.Errorf("unexpected alg: %v", token.Header["alg"])
			}
			return key, nil
		},
		jwt.WithIssuedAt(),
		jwt.WithExpirationRequired(),
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(expectedIssuer),
		jwt.WithAudience(v.botAppID),
	)
	return err
}

// getKey returns the RSA public key for the given key ID.
// Refreshes the JWKS cache when the key is not found or the cache has expired.
func (v *Validator) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	key, ok := v.keys[kid]
	expired := time.Since(v.fetchedAt) > keysCacheTTL
	v.mu.RUnlock()

	if ok && !expired {
		return key, nil
	}

	if err := v.refreshKeys(ctx); err != nil {
		return nil, fmt.Errorf("refresh JWKS: %w", err)
	}

	v.mu.RLock()
	key, ok = v.keys[kid]
	v.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("kid %q not found in JWKS", kid)
	}
	return key, nil
}

// refreshKeys fetches the current JWKS from Microsoft and updates the cache.
func (v *Validator) refreshKeys(ctx context.Context) error {
	jwksURI, err := v.fetchJWKSURI(ctx)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return err
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return err
	}

	newKeys := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" {
			continue
		}
		pub, err := rsaPublicKeyFromJWK(k.N, k.E)
		if err != nil {
			continue
		}
		newKeys[k.Kid] = pub
	}

	v.mu.Lock()
	v.keys = newKeys
	v.fetchedAt = time.Now()
	v.mu.Unlock()
	return nil
}

// fetchJWKSURI retrieves the JWKS URI from the Bot Framework OpenID config.
func (v *Validator) fetchJWKSURI(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.openIDConfigURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var cfg struct {
		JWKSURI string `json:"jwks_uri"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return "", err
	}
	if cfg.JWKSURI == "" {
		return "", fmt.Errorf("empty jwks_uri in Bot Framework OpenID config")
	}
	return cfg.JWKSURI, nil
}

// rsaPublicKeyFromJWK constructs an *rsa.PublicKey from base64url-encoded n and e.
func rsaPublicKeyFromJWK(nB64, eB64 string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nB64)
	if err != nil {
		return nil, fmt.Errorf("decode n: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eB64)
	if err != nil {
		return nil, fmt.Errorf("decode e: %w", err)
	}

	n := new(big.Int).SetBytes(nBytes)
	e := new(big.Int).SetBytes(eBytes)

	return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
}
