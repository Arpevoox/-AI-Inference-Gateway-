package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"ai-inference-gateway/internal/config"
)

type Provider struct {
	name      string
	apiBase  string
	apiKey   string
	weight   int
	enabled  bool
	client   *http.Client
	mu       sync.RWMutex
	failures int
	healthy bool
}

type ChatRequest struct {
	Model      string                   `json:"model"`
	Messages   []map[string]string     `json:"messages"`
	Temperature float                 `json:"temperature,omitempty"`
	MaxTokens  int                    `json:"max_tokens,omitempty"`
	Stream     bool                   `json:"stream,omitempty"`
}

type ChatResponse struct {
	ID         string        `json:"id"`
	Object    string        `json:"object"`
	Created   int64         `json:"created"`
	Model     string        `json:"model"`
	Choices   []Choice     `json:"choices"`
	Usage     Usage         `json:"usage"`
}

type Choice struct {
	Index        int              `json:"index"`
	Message     map[string]string `json:"message"`
	FinishReason string          `json:"finish_reason"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens     int `json:"total_tokens"`
}

type StreamChunk struct {
	ID      string       `json:"id"`
	Object string       `json:"object"`
	Created int64      `json:"created"`
	Model  string      `json:"model"`
	Choices []StreamChoice `json:"choices"`
}

type StreamChoice struct {
	Index        int      `json:"index"`
	Delta       Delta    `json:"delta"`
	FinishReason *string `json:"finish_reason,omitempty"`
}

type Delta struct {
	Role    string `json:"role,omitempty"`
	Content string `json:"content,omitempty"`
}

func NewProvider(cfg config.ProviderConfig) *Provider {
	return &Provider{
		name:     cfg.Name,
		apiBase:  cfg.APIBase,
		apiKey:   cfg.GetAPIKey(),
		weight:  cfg.Weight,
		enabled: cfg.Enabled,
		client: &http.Client{
			Timeout: 120 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost:  20,
				IdleConnTimeout:    30 * time.Second,
			},
		},
		healthy: true,
	}
}

func (p *Provider) Name() string {
	return p.name
}

func (p *Provider) Weight() int {
	return p.weight
}

func (p *Provider) IsHealthy() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.healthy
}

func (p *Provider) SetHealthy(healthy bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.healthy = healthy
	p.failures = 0
}

func (p *Provider) RecordFailure() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failures++
	if p.failures >= 5 {
		p.healthy = false
	}
}

func (p *Provider) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	url := p.apiBase + "/chat/completions"
	body, _ := json.Marshal(req)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("User-Agent", "AI-Inference-Gateway/1.0")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		p.RecordFailure()
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		p.RecordFailure()
		bodyData, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("provider returned status %d: %s", resp.StatusCode, string(bodyData))
	}

	p.SetHealthy(true)

	var chatResp ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &chatResp, nil
}

func (p *Provider) StreamChat(ctx context.Context, req ChatRequest) (<-chan []byte, <-chan error) {
	url := p.apiBase + "/chat/completions"
	body, _ := json.Marshal(req)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		errChan := make(chan<- error, 1)
		errChan <- fmt.Errorf("failed to create request: %w", err)
		return nil, errChan
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		errChan := make(chan error, 1)
		errChan <- fmt.Errorf("request failed: %w", err)
		return nil, errChan
	}

	dataChan := make(chan []byte, 100)
	errChan := make(chan error, 1)

	go func() {
		defer resp.Body.Close()
		defer close(dataChan)

		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				dataChan <- bytes.Clone(buf[:n])
			}
			if err != nil {
				break
			}
		}
	}()

	return dataChan, errChan
}

func (p *Provider) HealthCheck(ctx context.Context) bool {
	url := p.apiBase + "/models"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}

	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode < 500
}