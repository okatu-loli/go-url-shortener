package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	urlKeyPrefix   = "url:"
	clickKeyPrefix = "clicks:"
	dirtySetKey    = "clicks:dirty"
	urlCacheTTL    = 24 * time.Hour
)

// RedisCache implements service.Cache and provides the click-counter flush loop.
type RedisCache struct {
	client *redis.Client
}

// NewRedisCache connects to Redis and verifies connectivity.
func NewRedisCache(ctx context.Context, addr, password string) (*RedisCache, error) {
	client := redis.NewClient(&redis.Options{Addr: addr, Password: password})
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return &RedisCache{client: client}, nil
}

// Client exposes the underlying client (for health checks).
func (c *RedisCache) Client() *redis.Client { return c.client }

// Close closes the Redis client.
func (c *RedisCache) Close() error { return c.client.Close() }

func (c *RedisCache) GetURL(ctx context.Context, code string) (string, bool, error) {
	v, err := c.client.Get(ctx, urlKeyPrefix+code).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (c *RedisCache) SetURL(ctx context.Context, code, longURL string) error {
	return c.client.Set(ctx, urlKeyPrefix+code, longURL, urlCacheTTL).Err()
}

func (c *RedisCache) DeleteURL(ctx context.Context, code string) error {
	return c.client.Del(ctx, urlKeyPrefix+code).Err()
}

// IncrClick increments the pending counter and marks the code dirty atomically.
func (c *RedisCache) IncrClick(ctx context.Context, code string) error {
	pipe := c.client.TxPipeline()
	pipe.Incr(ctx, clickKeyPrefix+code)
	pipe.SAdd(ctx, dirtySetKey, code)
	_, err := pipe.Exec(ctx)
	return err
}

// PendingClicks returns the current un-flushed click delta for a code.
func (c *RedisCache) PendingClicks(ctx context.Context, code string) (int64, error) {
	v, err := c.client.Get(ctx, clickKeyPrefix+code).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return v, err
}

// FlushFunc applies a click delta for a code to durable storage.
type FlushFunc func(ctx context.Context, code string, delta int64) error

// FlushDirty drains the dirty set, atomically claiming each code's delta and
// applying it through flush. Codes are re-marked dirty on failure.
//
// Ordering matters for concurrency safety: SRem happens BEFORE the counter is
// claimed. If a concurrent IncrClick runs in the window, it re-adds the code to
// the dirty set (so the code is not stranded) and its increment is captured by a
// later flush cycle. GETDEL claims the counter and deletes the key atomically,
// so no clicks are lost or double-counted, and counter keys don't accumulate.
func (c *RedisCache) FlushDirty(ctx context.Context, flush FlushFunc) error {
	codes, err := c.client.SMembers(ctx, dirtySetKey).Result()
	if err != nil {
		return err
	}
	for _, code := range codes {
		// Drop the dirty mark first; a concurrent INCR will re-add it.
		c.client.SRem(ctx, dirtySetKey, code)
		// Atomically claim the accumulated delta and delete the counter key.
		prev, err := c.client.GetDel(ctx, clickKeyPrefix+code).Int64()
		if errors.Is(err, redis.Nil) {
			prev = 0
		} else if err != nil {
			return err
		}
		if prev == 0 {
			continue
		}
		if err := flush(ctx, code, prev); err != nil {
			// Put the delta back so it isn't lost.
			c.client.IncrBy(ctx, clickKeyPrefix+code, prev)
			c.client.SAdd(ctx, dirtySetKey, code)
			return err
		}
	}
	return nil
}
