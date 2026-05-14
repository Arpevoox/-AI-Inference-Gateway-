package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server         ServerConfig         `yaml:"server"`
	Providers     []ProviderConfig   `yaml:"providers"`
	RateLimit     RateLimitConfig   `yaml:"rate_limit"`
	Cache         CacheConfig      `yaml:"cache"`
	Observability ObservabilityConfig `yaml:"observability"`
}

type ServerConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

type ProviderConfig struct {
	Name     string `yaml:"name"`
	APIBase string `yaml:"api_base"`
	APIKey  string `yaml:"api_key"`
	Weight  int    `yaml:"weight"`
	Enabled bool   `yaml:"enabled"`
}

type RateLimitConfig struct {
	Enabled      bool   `yaml:"enabled"`
	RedisURL     string `yaml:"redis_url"`
	DefaultRate int    `yaml:"default_rate"`
	DefaultBurst int   `yaml:"default_burst"`
}

type CacheConfig struct {
	Enabled    bool   `yaml:"enabled"`
	RedisURL   string `yaml:"redis_url"`
	TTLSeconds int    `yaml:"ttl_seconds"`
	MaxEntries int    `yaml:"max_entries"`
}

type ObservabilityConfig struct {
	OTelEndpoint string `yaml:"otel_endpoint"`
	ServiceName string `yaml:"service_name"`
}

func (p *ProviderConfig) GetAPIKey() string {
	apiKey := p.APIKey
	if len(apiKey) > 1 && apiKey[0] == '$' {
		apiKey = os.Getenv(apiKey[1:])
	}
	return apiKey
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	// Validate providers
	totalWeight := 0
	for i := range cfg.Providers {
		if cfg.Providers[i].Enabled {
			totalWeight += cfg.Providers[i].Weight
		}
	}
	if totalWeight == 0 {
		return nil, fmt.Errorf("no enabled providers with weight > 0")
	}

	return &cfg, nil
}

func (c *Config) GetServerAddr() string {
	return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port)
}

func (c *Config) GetEnabledProviders() []ProviderConfig {
	var result []ProviderConfig
	for _, p := range c.Providers {
		if p.Enabled && p.Weight > 0 {
			result = append(result, p)
		}
	}
	return result
}