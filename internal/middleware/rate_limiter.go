package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type RateLimiter struct {
	client     *redis.Client
	enabled    bool
	defaultRate int
	defaultBurst int

	mu         sync.RWMutex
	local      map[string]*TokenBucket
	localRate  map[string]int
	localBurst map[string]int

	counter    metric.Int64Counter
}

type TokenBucket struct {
	tokens    float64
	maxTokens float64
	refillRate float64
	lastRefill time.Time
	mu        sync.Mutex
}

func NewRateLimiter(redisURL string, defaultRate int, defaultBurst int, enabled bool) (*RateLimiter, error) {
	var client *redis.Client

	if enabled && redisURL != "" {
		client = redis.NewClient(&redis.Options{
			Addr:     strings.TrimPrefix(redisURL, "redis://"),
			Password: "",
			DB:       0,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := client.Ping(ctx).Err(); err != nil {
			return nil, fmt.Errorf("failed to connect to redis: %w", err)
		}
	}

	// Register metrics
	meter := otel.Meter("rate-limiter")
	counter, _ := meter.Int64Counter("rate_limit_exceeded",
		metric.WithDescription("Number of requests rejected due to rate limiting"),
	)

	return &RateLimiter{
		client:     client,
		enabled:   enabled,
		defaultRate: defaultRate,
		defaultBurst: defaultBurst,
		local:     make(map[string]*TokenBucket),
		localRate: make(map[string]int),
		localBurst: make(map[string]int),
		counter:  counter,
	}, nil
}

func (rl *RateLimiter) IsEnabled() bool {
	return rl.enabled
}

func (rl *RateLimiter) Allow(ctx context.Context, apiKey string) (bool, error) {
	if !rl.enabled {
		return true, nil
	}

	// Try Redis-based distributed rate limiting first
	if rl.client != nil {
		return rl.allowRedis(ctx, apiKey)
	}

	// Fall back to local token bucket
	return rl.allowLocal(ctx, apiKey), nil
}

func (rl *RateLimiter) allowRedis(ctx context.Context, apiKey string) (bool, error) {
	key := "ratelimit:" + apiKey
	rate := rl.defaultRate
	burst := rl.defaultBurst

	// Get current tokens from Redis
	now := time.Now().UnixMilli()
	script := redis.NewScript(`
		local key = KEYS[1]
		local now = tonumber(ARGV[1])
		local rate = tonumber(ARGV[2])
		local burst = tonumber(ARGV[3])

		local tokens = tonumber(redis.call('GET', key .. ':tokens') or burst)
		local last_refill = tonumber(redis.call('GET', key .. ':last') or 0)

		if now > last_refill then
			local elapsed = (now - last_refill) / 1000.0
			tokens = math.min(burst, tokens + elapsed * rate)
			last_refill = now
		end

		if tokens >= 1 then
			tokens = tokens - 1
			redis.call('SET', key .. ':tokens', tokens)
			redis.call('SET', key .. ':last', last_refill)
			redis.call('EXPIRE', key, 60)
			return 1
		else
			redis.call('SET', key .. ':tokens', tokens)
			redis.call('SET', key .. ':last', last_refill)
			redis.call('EXPIRE', key, 60)
			return 0
		end
	`)

	result, err := script.Run(ctx, rl.client, []string{key}, now, rate, burst).Int()
	if err != nil {
		// Fall back to local rate limiting on error
		return rl.allowLocal(ctx, apiKey), nil
	}

	allowed := result == 1
	if !allowed {
		rl.counter.Add(ctx, 1, metric.WithAttributes(
			attribute.String("api_key", apiKey[:min(8, len(apiKey))]),
		))
	}

	return allowed, nil
}

func (rl *RateLimiter) allowLocal(ctx context.Context, apiKey string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	bucket, exists := rl.local[apiKey]
	if !exists {
		rate := rl.defaultRate
		burst := rl.defaultBurst
		bucket = &TokenBucket{
			tokens:    float64(burst),
			maxTokens: float64(burst),
			refillRate: float64(rate),
			lastRefill: time.Now(),
		}
		rl.local[apiKey] = bucket
		rl.localRate[apiKey] = rate
		rl.localBurst[apiKey] = burst
	}

	bucket.mu.Lock()
	defer bucket.mu.Unlock()

	// Refill tokens
	now := time.Now()
	elapsed := now.Sub(bucket.lastRefill).Seconds()
	bucket.tokens = min(bucket.maxTokens, bucket.tokens+elapsed*bucket.refillRate)
	bucket.lastRefill = now

	if bucket.tokens >= 1 {
		bucket.tokens -= 1
		return true
	}

	return false
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// SetRate sets the rate limit for a specific API key
func (rl *RateLimiter) SetRate(apiKey string, rate int, burst int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.localRate[apiKey] = rate
	rl.localBurst[apiKey] = burst

	if existing, ok := rl.local[apiKey]; ok {
		existing.mu.Lock()
		existing.refillRate = float64(rate)
		existing.maxTokens = float64(burst)
		existing.mu.Unlock()
	} else {
		rl.local[apiKey] = &TokenBucket{
			tokens:    float64(burst),
			maxTokens: float64(burst),
			refillRate: float64(rate),
			lastRefill: time.Now(),
		}
	}
}

// GetStats returns rate limiter statistics
func (rl *RateLimiter) GetStats(ctx context.Context) (map[string]interface{}, error) {
	stats := map[string]interface{}{
		"enabled":      rl.enabled,
		"default_rate": rl.defaultRate,
		"default_burst": rl.defaultBurst,
	}

	if rl.client != nil {
		keys, err := rl.client.Keys(ctx, "ratelimit:*").Result()
		if err == nil {
			stats["keys"] = len(keys)
		}
	}

	rl.mu.RLock()
	stats["local_keys"] = len(rl.local)
	rl.mu.RUnlock()

	return stats, nil
}

// Close closes the Redis connection
func (rl *RateLimiter) Close() error {
	if rl.client != nil {
		return rl.client.Close()
	}
	return nil
}

// Middleware returns a Gin middleware for rate limiting
func (rl *RateLimiter) Middleware() func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		apiKey := r.Header.Get("Authorization")
		if apiKey == "" {
			apiKey = r.URL.Query().Get("api_key")
		}

		if apiKey == "" {
			return true // Skip rate limiting if no API key
		}

		// Extract actual key from "Bearer xxx" format
		if strings.HasPrefix(apiKey, "Bearer ") {
			apiKey = strings.TrimPrefix(apiKey, "Bearer ")
		}

		ctx := r.Context()
		allowed, err := rl.Allow(ctx, apiKey)
		if err != nil {
			// On error, allow the request
			return true
		}

		if !allowed {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return false
		}

		return true
	}
}