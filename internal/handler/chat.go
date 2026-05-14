package handler

import (
	"context"
	"encoding/json"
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
	router      *router.Router
	cache       *cache.CacheManager
	rateLimiter *middleware.RateLimiter
	fallbackMgr *fallback.FallbackManager
	counter    metric.Int64Counter
}

func NewHandler(r *router.Router, c *cache.CacheManager, rl *middleware.RateLimiter) *Handler {
	meter := otel.Meter("handler")
	counter, _ := meter.Int64Counter("requests_total",
		metric.WithDescription("Total number of requests"),
	)

	providers := make([]*provider.Provider, 0)
	for _, p := range r.GetHealthyProviders() {
		providers = append(providers, p)
	}
	if len(providers) == 0 {
		for _, p := range r.GetProviderStatus() {
			prov := r.GetProviderByName(p.Name)
			if prov != nil {
				providers = append(providers, prov)
			}
		}
	}

	fm := fallback.NewFallbackManager(providers)

	return &Handler{
		router:       r,
		cache:       c,
		rateLimiter: rl,
		fallbackMgr: fm,
		counter:    counter,
	}
}

// Chat handles the chat completion request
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
	var req provider.ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"message": err.Error(),
				"type":   "invalid_request_error",
			},
		})
		return
	}

	// Check cache for non-streaming requests
	if !req.Stream && h.cache != nil && h.cache.IsEnabled() {
		cacheKey := cache.GenerateCacheKey(req.Messages, req.Model)
		if cached, err := h.cache.Get(ctx, cacheKey); err == nil && cached != nil {
			var resp provider.ChatResponse
			if err := json.Unmarshal([]byte(cached.Response), &resp); err == nil {
				h.recordMetrics(ctx, "cache_hit", req.Model)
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

	if req.Stream {
		h.handleStreaming(c, p, req)
	} else {
		h.handleNonStreaming(c, p, req, startTime)
	}
}

func (h *Handler) handleNonStreaming(c *gin.Context, p *provider.Provider, req provider.ChatRequest, startTime time.Time) {
	ctx := c.Request.Context()

	resp, err := p.Chat(ctx, req)
	if err != nil {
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

	// Cache the response
	if h.cache != nil && h.cache.IsEnabled() {
		cacheKey := cache.GenerateCacheKey(req.Messages, req.Model)
		data, _ := json.Marshal(resp)
		h.cache.Set(ctx, cacheKey, string(data))
	}

	h.recordMetrics(ctx, "success", p.Name())
	_ = time.Since(startTime)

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
				h.recordMetrics(ctx, "error", p.Name())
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

func (h *Handler) recordMetrics(ctx context.Context, status string, prov string) {
	h.counter.Add(ctx, 1, metric.WithAttributes(
		attribute.String("status", status),
		attribute.String("provider", prov),
	))
}