// Package openbao provides a KV v2 client for OpenBao (Vault-compatible).
// The service uses it to store and revoke Slack bot tokens.
package openbao

import (
	"context"
	"fmt"
	"strings"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	vault "github.com/hashicorp/vault/api"
)

// Client wraps the HashiCorp Vault SDK, which is wire-compatible with OpenBao.
// Swap the import for github.com/openbao/openbao/api/v2 if the team prefers
// the native OpenBao client.
type Client struct {
	vc *vault.Client
}

// New creates an authenticated OpenBao client.
// addr is cfg.OpenBaoAddr; token is the service-account token from the mounted file.
func New(addr, token string) (*Client, error) {
	cfg := vault.DefaultConfig()
	cfg.Address = addr

	vc, err := vault.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("openbao new client: %w", err)
	}
	vc.SetToken(token)
	return &Client{vc: vc}, nil
}

// WriteSecret writes data to a KV v2 path.
// path uses the format "mount/sub/path", e.g. "notification/tenants/<id>/slack".
// The first path segment is treated as the KV mount name.
func (c *Client) WriteSecret(ctx context.Context, path string, data map[string]any) (err error) {
	ctx, end := gincommon.StartSpan(ctx, "notification-api", "openbao.write_secret",
		gincommon.WithSpanKind(gincommon.SpanKindClient),
		gincommon.WithSpanAttribute("peer.service", "openbao"),
	)
	defer func() { end(err) }()

	mount, sub, err := splitPath(path)
	if err != nil {
		return err
	}
	_, err = c.vc.KVv2(mount).Put(ctx, sub, data)
	return err
}

// DeleteSecret deletes a KV v2 secret at path (all versions).
// Best-effort: callers should log the error but not fail on it.
func (c *Client) DeleteSecret(ctx context.Context, path string) (err error) {
	ctx, end := gincommon.StartSpan(ctx, "notification-api", "openbao.delete_secret",
		gincommon.WithSpanKind(gincommon.SpanKindClient),
		gincommon.WithSpanAttribute("peer.service", "openbao"),
	)
	defer func() { end(err) }()

	mount, sub, err := splitPath(path)
	if err != nil {
		return err
	}
	return c.vc.KVv2(mount).Delete(ctx, sub)
}

// ReadSecret fetches the latest version of a KV v2 secret.
// Returns nil, nil when the secret does not exist.
func (c *Client) ReadSecret(ctx context.Context, path string) (_ map[string]any, err error) {
	ctx, end := gincommon.StartSpan(ctx, "notification-api", "openbao.read_secret",
		gincommon.WithSpanKind(gincommon.SpanKindClient),
		gincommon.WithSpanAttribute("peer.service", "openbao"),
	)
	defer func() { end(err) }()

	mount, sub, err := splitPath(path)
	if err != nil {
		return nil, err
	}
	secret, err := c.vc.KVv2(mount).Get(ctx, sub)
	if err != nil {
		return nil, err
	}
	if secret == nil {
		return nil, nil
	}
	return secret.Data, nil
}

// splitPath splits "mount/sub/path" into ("mount", "sub/path").
func splitPath(path string) (mount, sub string, err error) {
	idx := strings.Index(path, "/")
	if idx < 0 {
		return "", "", fmt.Errorf("openbao: invalid path %q — must be mount/subpath", path)
	}
	return path[:idx], path[idx+1:], nil
}
