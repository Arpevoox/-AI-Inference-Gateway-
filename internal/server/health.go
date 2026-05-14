package server

import (
	"context"
	"log"
	"sync"
	"time"

	"ai-inference-gateway/internal/provider"
	"ai-inference-gateway/internal/router"
)

type HealthChecker struct {
	router    *router.Router
	interval time.Duration
	mu       sync.RWMutex
	status   map[string]ProviderHealth
	ctx      context.Context
	cancel   context.CancelFunc
}

type ProviderHealth struct {
	Name       string    `json:"name"`
	Healthy   bool      `json:"healthy"`
	LastCheck time.Time `json:"last_check"`
	LatencyMs int64     `json:"latency_ms"`
}

func NewHealthChecker(r *router.Router, interval time.Duration) *HealthChecker {
	ctx, cancel := context.WithCancel(context.Background())
	return &HealthChecker{
		router:    r,
		interval: interval,
		status:   make(map[string]ProviderHealth),
		ctx:      ctx,
		cancel:   cancel,
	}
}

func (hc *HealthChecker) Start() {
	go hc.run()
}

func (hc *HealthChecker) Stop() {
	hc.cancel()
}

func (hc *HealthChecker) run() {
	ticker := time.NewTicker(hc.interval)
	defer ticker.Stop()

	for {
		select {
		case <-hc.ctx.Done():
			return
		case <-ticker.C:
			hc.check()
		}
	}
}

func (hc *HealthChecker) check() {
	providers := hc.router.GetProviderStatus()

	for _, p := range providers {
		prov := hc.router.GetProviderByName(p.Name)
		if prov == nil {
			continue
		}

		start := time.Now()
		ctx, cancel := context.WithTimeout(hc.ctx, 5*time.Second)
		healthy := prov.HealthCheck(ctx)
		latency := time.Since(start).Milliseconds()
		cancel()

		hc.mu.Lock()
		hc.status[p.Name] = ProviderHealth{
			Name:       p.Name,
			Healthy:   healthy,
			LastCheck: time.Now(),
			LatencyMs: latency,
		}
		hc.mu.Unlock()

		if !healthy {
			log.Printf("Provider %s is unhealthy (latency: %dms)", p.Name, latency)
		}
	}
}

func (hc *HealthChecker) GetStatus() map[string]ProviderHealth {
	hc.mu.RLock()
	defer hc.mu.RUnlock()

	status := make(map[string]ProviderHealth)
	for k, v := range hc.status {
		status[k] = v
	}
	return status
}