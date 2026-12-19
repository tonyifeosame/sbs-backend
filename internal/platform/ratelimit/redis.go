package ratelimit

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// fixedWindow increments the window counter and sets its expiry atomically.
var fixedWindow = redis.NewScript(`
local count = redis.call("INCR", KEYS[1])
if count == 1 then redis.call("PEXPIRE", KEYS[1], ARGV[1]) end
return {count, redis.call("PTTL", KEYS[1])}
`)

// Redis is a fixed-window limiter shared across API instances. The window
// allows RequestsPerMinute requests per minute; Burst is not used. On any
// Redis error it uses the in-process fallback so that a Redis outage never
// blocks traffic (v3 A7).
type Redis struct {
	client   redis.Scripter
	cfg      Config
	fallback Limiter
	logger   *slog.Logger
	now      func() time.Time
}

// NewRedis returns a Redis-backed limiter with an in-process fallback.
func NewRedis(client redis.Scripter, cfg Config, logger *slog.Logger) *Redis {
	return &Redis{client: client, cfg: cfg, fallback: NewMemory(cfg), logger: logger, now: time.Now}
}

// Allow implements Limiter.
func (r *Redis) Allow(ctx context.Context, key string) (Decision, error) {
	window := time.Minute
	slot := r.now().Unix() / int64(window.Seconds())
	redisKey := "sbs:rl:" + key + ":" + strconv.FormatInt(slot, 10)
	res, err := fixedWindow.Run(ctx, r.client, []string{redisKey}, window.Milliseconds()).Int64Slice()
	if err != nil || len(res) != 2 {
		r.logger.WarnContext(ctx, "rate limiter: redis unavailable, using in-process fallback", slog.String("error", errString(err)))
		return r.fallback.Allow(ctx, key)
	}
	count, ttl := int(res[0]), time.Duration(res[1])*time.Millisecond
	if ttl < 0 {
		ttl = window
	}
	d := Decision{Limit: r.cfg.RequestsPerMinute, ResetAfter: ttl}
	d.Allowed = count <= r.cfg.RequestsPerMinute
	d.Remaining = max(0, r.cfg.RequestsPerMinute-count)
	if !d.Allowed {
		d.RetryAfter = ttl
	}
	return d, nil
}

func errString(err error) string {
	if err == nil {
		return "unexpected reply"
	}
	return err.Error()
}
