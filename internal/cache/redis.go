package cache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// StatsSnapshot reports lightweight runtime cache telemetry.
type StatsSnapshot struct {
	Enabled      bool    `json:"enabled"`
	Backend      string  `json:"backend"`
	Hits         int64   `json:"hits"`
	Misses       int64   `json:"misses"`
	Fallbacks    int64   `json:"fallbacks"`
	HitRate      float64 `json:"hit_rate"`
	ViewsFlushed int64   `json:"views_flushed"`
}

// Backend abstracts minimal Redis operations so CachedStore and RateLimiterPlugin
// can be tested offline without an external Redis server.
type Backend interface {
	Name() string
	Ping(ctx context.Context) error
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Del(ctx context.Context, keys ...string) error
	Incr(ctx context.Context, key string) (int64, error)
	HIncrBy(ctx context.Context, key, field string, delta int64) (int64, error)
	HGetAllAndDelete(ctx context.Context, key string) (map[string]int64, error)
	RateLimitAllow(ctx context.Context, key string, limit int, window time.Duration) (allowed bool, retryAfterSec int, err error)
	Close() error
}

// RedisBackend is a lightweight, fail-fast go-redis/v9 client tuned for single-host
// or multi-instance Agora deployments.
type RedisBackend struct {
	client *redis.Client
}

var (
	// Atomically reads all pending view deltas and deletes the hash so no increments are lost.
	hgetAllAndDelScript = redis.NewScript(`
local vals = redis.call('HGETALL', KEYS[1])
if #vals > 0 then
	redis.call('DEL', KEYS[1])
end
return vals
`)

	// Fixed-window atomic rate limiter returning {allowed(1/0), retry_after_sec}.
	rateLimitScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
	redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
if count > tonumber(ARGV[1]) then
	local pttl = redis.call('PTTL', KEYS[1])
	local sec = math.floor(pttl / 1000) + 1
	if sec < 1 then sec = 1 end
	return {0, sec}
end
return {1, 0}
`)
)

// NewRedisFromURL parses a standard redis:// or rediss:// URL and validates connectivity.
func NewRedisFromURL(ctx context.Context, rawURL string) (*RedisBackend, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("empty REDIS_URL")
	}
	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	opts.DialTimeout = 800 * time.Millisecond
	opts.ReadTimeout = 250 * time.Millisecond
	opts.WriteTimeout = 250 * time.Millisecond
	opts.PoolSize = 32
	opts.MinIdleConns = 4
	opts.MaxRetries = 1

	client := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return &RedisBackend{client: client}, nil
}

func (r *RedisBackend) Name() string { return "redis" }

func (r *RedisBackend) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

func (r *RedisBackend) Get(ctx context.Context, key string) ([]byte, bool, error) {
	data, err := r.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (r *RedisBackend) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return r.client.Set(ctx, key, val, ttl).Err()
}

func (r *RedisBackend) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return r.client.Del(ctx, keys...).Err()
}

func (r *RedisBackend) Incr(ctx context.Context, key string) (int64, error) {
	return r.client.Incr(ctx, key).Result()
}

func (r *RedisBackend) HIncrBy(ctx context.Context, key, field string, delta int64) (int64, error) {
	return r.client.HIncrBy(ctx, key, field, delta).Result()
}

func (r *RedisBackend) HGetAllAndDelete(ctx context.Context, key string) (map[string]int64, error) {
	raw, err := hgetAllAndDelScript.Run(ctx, r.client, []string{key}).StringSlice()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		return nil, err
	}
	out := make(map[string]int64, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		v, err := strconv.ParseInt(raw[i+1], 10, 64)
		if err == nil && v > 0 {
			out[raw[i]] = v
		}
	}
	return out, nil
}

func (r *RedisBackend) RateLimitAllow(ctx context.Context, key string, limit int, window time.Duration) (bool, int, error) {
	res, err := rateLimitScript.Run(ctx, r.client, []string{key}, limit, window.Milliseconds()).Int64Slice()
	if err != nil {
		return true, 0, err
	}
	if len(res) < 2 {
		return true, 0, nil
	}
	return res[0] == 1, int(res[1]), nil
}

func (r *RedisBackend) Close() error {
	return r.client.Close()
}
