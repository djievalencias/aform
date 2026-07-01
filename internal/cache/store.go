package cache

import (
	"context"
	"time"
)

// SessionStore is the contract consumers (handlers, middleware) depend on.
// *RedisStore satisfies it. Tests can provide a fake without touching Redis.
type SessionStore interface {
	SetSession(ctx context.Context, sessionID string, data map[string]interface{}, ttl time.Duration) error
	GetSession(ctx context.Context, sessionID string) (map[string]interface{}, error)
	DeleteSession(ctx context.Context, sessionID string) error
}
