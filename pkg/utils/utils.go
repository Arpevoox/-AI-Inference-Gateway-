package utils

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// GenerateID generates a random ID
func GenerateID(prefix string) string {
	bytes := make([]byte, 16)
	rand.Read(bytes)
	id := hex.EncodeToString(bytes)
	if prefix != "" {
		return prefix + "-" + id[:24]
	}
	return id[:24]
}

// ToJSON converts a value to JSON string
func ToJSON(v interface{}) string {
	data, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// FromJSON parses JSON into a value
func FromJSON(data string, v interface{}) error {
	return json.Unmarshal([]byte(data), v)
}

// NormalizeModelName normalizes model names to a canonical format
func NormalizeModelName(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))

	aliases := map[string]string{
		"gpt-4":          "gpt-4",
		"gpt-4-turbo":    "gpt-4-turbo",
		"gpt-3.5-turbo":  "gpt-3.5-turbo",
		"gpt-35-turbo":   "gpt-3.5-turbo",
		"deepseek-chat":  "deepseek-chat",
		"deepseek-coder": "deepseek-coder",
		"llama-2":       "llama-2",
		"llama2":        "llama-2",
	}

	if alias, ok := aliases[model]; ok {
		return alias
	}
	return model
}

// CountTokens estimates token count (approximate)
func CountTokens(text string) int {
	return len(text) / 4
}

// RetryConfig holds retry configuration
type RetryConfig struct {
	MaxAttempts int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
}

// DefaultRetryConfig returns a default retry configuration
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxAttempts: 3,
		BaseDelay:  100 * time.Millisecond,
		MaxDelay:  5 * time.Second,
	}
}