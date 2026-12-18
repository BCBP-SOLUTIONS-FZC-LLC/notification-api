package port

import "context"

// OpenBaoClient abstracts OpenBao KV v2 operations for Slack bot token storage (T-5, T-7, CB-1).
type OpenBaoClient interface {
	WriteSecret(ctx context.Context, path string, data map[string]any) error
	DeleteSecret(ctx context.Context, path string) error
	ReadSecret(ctx context.Context, path string) (map[string]any, error)
}
