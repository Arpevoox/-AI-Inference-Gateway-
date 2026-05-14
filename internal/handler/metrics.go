package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func MetricsHandler() gin.HandlerFunc {
	return gin.WrapH(promhttp.Handler())
}

func HealthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "healthy",
	})
}

func ReadyCheck(c *gin.Context) {
	// Could add checks for Redis connectivity, provider health, etc.
	c.JSON(http.StatusOK, gin.H{
		"status": "ready",
	})
}