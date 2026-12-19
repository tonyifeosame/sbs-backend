// Package redisx opens the optional Redis client (cache, rate limiting, ephemeral
// state). Redis is never the source of truth (v3 A7).
package redisx

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
)

// Open parses the URL and returns a client. It does not require Redis to be
// reachable: callers treat Redis failures as degraded, not fatal.
func Open(c config.RedisConfig) (*redis.Client, error) {
	opts, err := redis.ParseURL(c.URL.Reveal())
	if err != nil {
		return nil, errors.New("invalid SBS_REDIS_URL") // never echo the URL
	}
	opts.DialTimeout = 2 * time.Second
	opts.ReadTimeout = time.Second
	opts.WriteTimeout = time.Second
	opts.ClientName = "surebetslips"
	return redis.NewClient(opts), nil
}

// Probe returns a readiness probe that pings Redis.
func Probe(c redis.UniversalClient) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if err := c.Ping(ctx).Err(); err != nil {
			return fmt.Errorf("redis ping: %w", err)
		}
		return nil
	}
}
