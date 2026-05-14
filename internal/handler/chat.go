package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"ai-inference-gateway/internal/cache"
	"ai-inference-gateway/internal/fallback"
	"ai-inference-gateway/internal/middleware"
	"ai-inference-gateway/internal/provider"
	"ai-inference-gateway/internal/router"
)

type Handler struct {
	router        *router.Router
	cache         *cache.CacheManager
	rateLimiter   *middleware.RateLimiter
	fallbackMgr   *fallback.FallbackManager
	counter       metric.Int64Counter
	latencyHist   metric.Float64Histogram
}

func NewHandler(r *router.Router, c *cache.CacheManager, rl *middleware.RateLimiter) *Handler {
	meter := otel.Meter("handler")
	counter, _ := meter.Int64Counter("requests_total",
		metric.WithDescription("Total number of requests"),
	)
	latencyHist, _ := meter.Float64Histogram("request_latency",
		metric.WithDescription("Request latency in seconds"),
	)

	// Create fallback manager with router's providers
	providers := make([]*provider.Provider, 0)
	for _, p := range r.GetHealthyProviders() {
		providers = append(providers, p)
	}
	if len(providers) == 0 {
		// Fallback to all providers if none are healthy yet
		for _, p := range r.GetProviderStatus() {
			prov := r.GetProviderByName(p.Name)
			if prov != nil {
				providers = append(providers, prov)
			}
		}
	}

	fm := fallback.NewFallbackManager(providers)

	return &Handler{
		router:        r,
		cache:        c,
		rateLimiter:  rl,
		fallbackMgr:  fm,
		counter:     counter,
		latencyHist: latencyHist,
	}
}

// ChatRequest represents the incoming chat request
type ChatRequest struct {
	Model      string                   `json:"model"`
	Messages   []map[string]string     `json:"messages"`
	Temperature float                 `json:"temperature,omitempty"`
	MaxTokens  int                    `json:"max_tokens,omitempty"`
	Stream     bool                   `json:"stream,omitempty"`
}

// ChatResponse represents the chat completion response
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

func (h *Handler) Chat(c *gin.Context) {
	startTime := time.Now()
	ctx := c.Request.Context()

	// Check rate limit
	if h.rateLimiter != nil && h.rateLimiter.IsEnabled() {
		apiKey := c.GetHeader("Authorization")
		if apiKey == "" {
			apiKey = c.Query("api_key")
		}
		if apiKey != "" {
			allowed, err := h.rateLimiter.Allow(ctx, apiKey)
			if err != nil || !allowed {
				c.JSON(http.StatusTooManyRequests, gin.H{
					"error": gin.H{
						"message": "Rate limit exceeded",
						"type":   "rate_limit_error",
					},
				})
				return
			}
		}
	}

	// Parse request
	var req ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"message": err.Error(),
				"type":   "invalid_request_error",
			},
		})
		return
	}

	// Check cache if not streaming
	if !req.Stream && h.cache != nil && h.cache.IsEnabled() {
		cacheKey := cache.GenerateCacheKey(req.Messages, req.Model)
		if cached, err := h.cache.Get(ctx, cacheKey); err == nil && cached != nil {
			var resp ChatResponse
			if err := json.Unmarshal([]byte(cached.Response), &resp); err == nil {
				c.JSON(http.StatusOK, resp)
				return
			}
		}
	}

	// Get provider via weighted routing
	p := h.router.GetProvider(ctx)
	if p == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": gin.H{
				"message": "No providers available",
				"type":   "provider_error",
			},
		})
		return
	}

	// Build provider request
	provReq := provider.ChatRequest{
		Model:       req.Model,
		Messages:   req.Messages,
		Temperature: req.Temperature,
		MaxTokens:  req.MaxTokens,
		Stream:     req.Stream,
	}

	// Make the request
	if req.Stream {
		h.handleStreaming(c, p, provReq)
	} else {
		h.handleNonStreaming(c, p, provReq, startTime)
	}
}

func (h *Handler) handleNonStreaming(c *gin.Context, p *provider.Provider, req provider.ChatRequest, startTime time.Time) {
	ctx := c.Request.Context()

	resp, err := p.Chat(ctx, req)
	if err != nil {
		// Try fallback
		result, fallbackProv, fallErr := h.fallbackMgr.ExecuteWithFallback(ctx, func(prov *provider.Provider) (interface{}, error) {
			return prov.Chat(ctx, req)
		})

		if fallErr != nil {
			h.recordMetrics(ctx, "error", p.Name())
			c.JSON(http.StatusBadGateway, gin.H{
				"error": gin.H{
					"message": fallErr.Error(),
					"type":   "provider_error",
					"provider": fallbackProv.Name(),
				},
			})
			return
		}

		resp = result.(*provider.ChatResponse)
		p = fallbackProv
	}

	// If response is successful, try to cache it
	if h.cache != nil && h.cache.IsEnabled() {
		cacheKey := cache.GenerateCacheKey(req.Messages, req.Model)
		provResp := provider.ChatResponse{
			ID:         resp.ID,
			Object:     resp.Object,
			Created:   resp.Created,
			Model:     resp.Model,
			Choices:   resp.Choices,
			Usage:     resp.Usage,
		}
		data, _ := json.Marshal(provResp)
		h.cache.Set(ctx, cacheKey, string(data))
	}

	elapsed := time.Since(startTime).Seconds()
	h.recordMetrics(ctx, "success", p.Name())

	c.JSON(http.StatusOK, resp)
}

func (h *Handler) handleStreaming(c *gin.Context, p *provider.Provider, req provider.ChatRequest) {
	ctx := c.Request.Context()

	dataChan, errChan := p.StreamChat(ctx, req)

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Transfer-Encoding", "chunked")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "Streaming not supported",
				"type":   "stream_error",
			},
		})
		return
	}

	for {
		select {
		case data, ok := <-dataChan:
			if !ok {
				return
			}
			c.Writer.Write(data)
			flusher.Flush()
		case err := <-errChan:
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{
					"error": gin.H{
						"message": err.Error(),
						"type":   "provider_error",
					},
				})
			}
			return
		case <-ctx.Done():
			return
		}
	}
}

func (h *Handler) recordMetrics(ctx context.Context, status string, provider string) {
	h.counter.Add(ctx, 1, metric.WithAttributes(
		attribute.String("status", status),
		attribute.String("provider", provider),
	))
}

func timeSince(t time.Time) time.Duration {
	return time.Since(t)
}