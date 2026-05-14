package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"

	"ai-inference-gateway/internal/cache"
	"ai-inference-gateway/internal/config"
	"ai-inference-gateway/internal/handler"
	"ai-inference-gateway/internal/middleware"
	"ai-inference-gateway/internal/router"
)

var (
	buildVersion = "dev"
	buildCommit  = "unknown"
)

func main() {
	// Load configuration
	configPath := "config.yaml"
	if len(os.Args) > 1 {
		configPath = os.Args[1]
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Initialize observability
	shutdown, err := initObservability(cfg)
	if err != nil {
		log.Printf("Warning: Failed to initialize observability: %v", err)
	} else {
		defer shutdown()
	}

	// Initialize router
	r := router.NewRouter(cfg.GetEnabledProviders())

	// Initialize cache
	c, err := cache.NewCacheManager(cfg.Cache.RedisURL, cfg.Cache.TTLSeconds, cfg.Cache.MaxEntries, cfg.Cache.Enabled)
	if err != nil {
		log.Printf("Warning: Failed to initialize cache: %v", err)
		c = &cache.CacheManager{Enabled: false}
	}

	// Initialize rate limiter
	rl, err := middleware.NewRateLimiter(cfg.RateLimit.RedisURL, cfg.RateLimit.DefaultRate, cfg.RateLimit.DefaultBurst, cfg.RateLimit.Enabled)
	if err != nil {
		log.Printf("Warning: Failed to initialize rate limiter: %v", err)
		rl = &middleware.RateLimiter{Enabled: false}
	}

	// Initialize handlers
	h := handler.NewHandler(r, c, rl)
	adminH := handler.NewAdminHandler(r, c, rl)

	// Setup Gin
	gin.SetMode(gin.ReleaseMode)
	e := gin.New()
	e.Use(gin.Recovery())
	e.Use(gin.Logger())

	// Add OpenTelemetry middleware
	e.Use(otelginMiddleware(cfg.Observability.ServiceName))

	// Health endpoints
	e.GET("/health", handler.HealthCheck)
	e.GET("/ready", handler.ReadyCheck)

	// Metrics endpoint
	e.GET("/metrics", handler.MetricsHandler())

	// API v1 endpoints
	v1 := e.Group("/v1")
	{
		v1.POST("/chat/completions", h.Chat)
	}

	// Admin endpoints
	admin := e.Group("/admin")
	{
		admin.GET("/providers", adminH.GetProviders)
		admin.POST("/routes/weights", adminH.UpdateWeights)
		admin.POST("/routes/weight", adminH.UpdateWeight)
		admin.POST("/cache/clear", adminH.ClearCache)
		admin.GET("/stats", adminH.GetStats)
		admin.GET("/distribution", adminH.GetDistribution)
	}

	// Create server
	srv := &http.Server{
		Addr:    cfg.GetServerAddr(),
		Handler: e,
	}

	// Start server in goroutine
	go func() {
		log.Printf("Starting AI Inference Gateway v%s/%s on %s", buildVersion, buildCommit, cfg.GetServerAddr())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	// Cleanup
	c.Close()
	rl.Close()

	log.Println("Server exited")
}

func otelginMiddleware(serviceName string) gin.HandlerFunc {
	return otelgin.Middleware(serviceName)
}

func initObservability(cfg *config.Config) (func() error, error) {
	ctx := context.Background()

	// Setup trace exporter
	traceExporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create trace exporter: %w", err)
	}

	// Setup metric exporter
	metricExporter, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create metric exporter: %w", err)
	}

	// Create resource
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceNameKey.String(cfg.Observability.ServiceName),
			semconv.ServiceVersionKey.String(buildVersion),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create resource: %w", err)
	}

	// Setup tracer provider
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)

	// Setup meter provider
	mp := metric.NewMeterProvider(
		metric.WithReader(metric.NewPeriodicReader(metricExporter)),
		metric.WithResource(res),
	)
	otel.SetMeterProvider(mp)

	return func() error {
		if err := tp.Shutdown(ctx); err != nil {
			return err
		}
		return mp.Shutdown(ctx)
	}, nil
}