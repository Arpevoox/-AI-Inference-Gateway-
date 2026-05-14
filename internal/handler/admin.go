package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-inference-gateway/internal/cache"
	"ai-inference-gateway/internal/middleware"
	"ai-inference-gateway/internal/router"
)

type AdminHandler struct {
	router      *router.Router
	cache       *cache.CacheManager
	rateLimiter *middleware.RateLimiter
}

func NewAdminHandler(r *router.Router, c *cache.CacheManager, rl *middleware.RateLimiter) *AdminHandler {
	return &AdminHandler{
		router:      r,
		cache:       c,
		rateLimiter: rl,
	}
}

func (h *AdminHandler) GetProviders(c *gin.Context) {
	status := h.router.GetProviderStatus()
	c.JSON(http.StatusOK, gin.H{
		"providers": status,
	})
}

type WeightUpdateRequest struct {
	Weights map[string]int `json:"weights"`
}

func (h *AdminHandler) UpdateWeights(c *gin.Context) {
	var req WeightUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	if err := h.router.UpdateWeightsBatch(req.Weights); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Weights updated",
		"weights": req.Weights,
	})
}

type SingleWeightUpdateRequest struct {
	Name   string `json:"name"`
	Weight int    `json:"weight"`
}

func (h *AdminHandler) UpdateWeight(c *gin.Context) {
	var req SingleWeightUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	if err := h.router.UpdateWeight(req.Name, req.Weight); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Weight updated",
		"name":   req.Name,
		"weight": req.Weight,
	})
}

func (h *AdminHandler) ClearCache(c *gin.Context) {
	ctx := c.Request.Context()

	if h.cache != nil && h.cache.IsEnabled() {
		if err := h.cache.Clear(ctx); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": err.Error(),
			})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Cache cleared",
	})
}

func (h *AdminHandler) GetStats(c *gin.Context) {
	ctx := c.Request.Context()

	status := make(map[string]interface{})

	// Router status
	status["providers"] = h.router.GetProviderStatus()

	// Cache status
	if h.cache != nil {
		cacheStats, _ := h.cache.Stats(ctx)
		status["cache"] = cacheStats
	}

	// Rate limiter status
	if h.rateLimiter != nil {
		rlStats, _ := h.rateLimiter.GetStats(ctx)
		status["rate_limiter"] = rlStats
	}

	c.JSON(http.StatusOK, status)
}

func (h *AdminHandler) GetDistribution(c *gin.Context) {
	dist := h.router.CalculateDistribution()
	c.JSON(http.StatusOK, gin.H{
		"distribution": dist,
	})
}