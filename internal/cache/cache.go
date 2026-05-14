package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type CacheManager struct {
	client    *redis.Client
	ttl      time.Duration
	enabled  bool
	maxEntries int
}

type CacheEntry struct {
	Response  string    `json:"response"`
	CreatedAt int64     `json:"created_at"`
}

func NewCacheManager(redisURL string, ttlSeconds int, maxEntries int, enabled bool) (*CacheManager, error) {
	if !enabled || redisURL == "" {
		return &CacheManager{enabled: false}, nil
	}

	client := redis.NewClient(&redis.Options{
		Addr:     strings.TrimPrefix(redisURL, "redis://"),
		Password: "",
		DB:       0,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	return &CacheManager{
		client:      client,
		ttl:         time.Duration(ttlSeconds) * time.Second,
		enabled:    true,
		maxEntries: maxEntries,
	}, nil
}

func (cm *CacheManager) IsEnabled() bool {
	return cm.enabled
}

// GenerateCacheKey generates a semantic cache key based on messages
func GenerateCacheKey(messages []map[string]string, model string) string {
	// Normalize messages for caching (remove extra whitespace, lowercase)
	var normalized []string
	normalized = append(normalized, model)
	for _, msg := range messages {
		role := msg["role"]
		content := msg["content"]
		normalized = append(normalized, role+":"+strings.TrimSpace(content))
	}

	keyStr := strings.Join(normalized, "|")
	hash := sha256.Sum256([]byte(keyStr))
	return "cache:" + hex.EncodeToString(hash[:])
}

func (cm *CacheManager) Get(ctx context.Context, key string) (*CacheEntry, error) {
	if !cm.enabled {
		return nil, nil
	}

	data, err := cm.client.Get(ctx, key).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, err
	}

	var entry CacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil, err
	}

	return &entry, nil
}

func (cm *CacheManager) Set(ctx context.Context, key string, response string) error {
	if !cm.enabled {
		return nil
	}

	entry := CacheEntry{
		Response:  response,
		CreatedAt: time.Now().Unix(),
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}

	if err := cm.client.Set(ctx, key, data, cm.ttl).Err(); err != nil {
		return err
	}

	return nil
}

// Delete removes a key from cache
func (cm *CacheManager) Delete(ctx context.Context, key string) error {
	if !cm.enabled {
		return nil
	}

	return cm.client.Del(ctx, key).Err()
}

// Clear removes all keys with the cache prefix
func (cm *CacheManager) Clear(ctx context.Context) error {
	if !cm.enabled {
		return nil
	}

	iter := cm.client.Scan(ctx, 0, "cache:*", 0).Iterator()
	ctx_ := context.Background()

	for iter.Next(ctx_) {
		if err := cm.client.Del(ctx_, iter.Val()).Err(); err != nil {
			return err
		}
	}

	return iter.Err()
}

// GetStats returns cache statistics
func (cm *CacheManager) Stats(ctx context.Context) (map[string]interface{}, error) {
	if !cm.enabled {
		return map[string]interface{}{
			"enabled": false,
		}, nil
	}

	keys, err := cm.client.Keys(ctx, "cache:*").Result()
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"enabled":    true,
		"entries":   len(keys),
		"max_entries": cm.maxEntries,
		"ttl_seconds": int(cm.ttl.Seconds()),
	}, nil
}

// Close closes the Redis connection
func (cm *CacheManager) Close() error {
	if cm.client != nil {
		return cm.client.Close()
	}
	return nil
}