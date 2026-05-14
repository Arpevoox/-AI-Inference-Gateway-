package router

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sync"

	"ai-inference-gateway/internal/config"
	"ai-inference-gateway/internal/provider"
)

type Router struct {
	mu        sync.RWMutex
	providers map[string]*provider.Provider
	weights   map[string]int
}

func NewRouter(cfg []config.ProviderConfig) *Router {
	providers := make(map[string]*provider.Provider)
	weights := make(map[string]int)

	for _, pc := range cfg {
		p := provider.NewProvider(pc)
		providers[pc.Name] = p
		if pc.Enabled {
			weights[pc.Name] = pc.Weight
		}
	}

	return &Router{
		providers: providers,
		weights:   weights,
	}
}

func (r *Router) GetProvider(ctx context.Context) *provider.Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Filter healthy providers
	var healthyProviders []string
	var totalWeight int

	for name, p := range r.providers {
		w, ok := r.weights[name]
		if !ok || w == 0 {
			continue
		}
		if p.IsHealthy() {
			healthyProviders = append(healthyProviders, name)
			totalWeight += w
		}
	}

	// If no healthy providers, fall back to all enabled providers
	if len(healthyProviders) == 0 {
		for name, w := range r.weights {
			if w > 0 {
				healthyProviders = append(healthyProviders, name)
				totalWeight += w
			}
		}
	}

	if len(healthyProviders) == 0 {
		return nil
	}

	// Weighted random selection
	randValue := rand.Intn(totalWeight)
	cumulative := 0

	for _, name := range healthyProviders {
		cumulative += r.weights[name]
		if randValue < cumulative {
			return r.providers[name]
		}
	}

	return r.providers[healthyProviders[0]]
}

func (r *Router) UpdateWeight(name string, weight int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.providers[name]
	if !ok {
		return fmt.Errorf("provider %s not found", name)
	}

	if weight > 0 {
		r.weights[name] = weight
		p.SetHealthy(true)
	} else {
		delete(r.weights, name)
	}

	return nil
}

func (r *Router) GetProviderStatus() []ProviderStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	status := make([]ProviderStatus, 0, len(r.providers))
	for name, p := range r.providers {
		w := r.weights[name]
		status = append(status, ProviderStatus{
			Name:    name,
			Weight:  w,
			Healthy: p.IsHealthy(),
		})
	}
	return status
}

type ProviderStatus struct {
	Name    string `json:"name"`
	Weight int    `json:"weight"`
	Healthy bool  `json:"healthy"`
}

func (r *Router) GetProviderByName(name string) *provider.Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.providers[name]
}

// UpdateWeightsBatch updates multiple weights at once
func (r *Router) UpdateWeightsBatch(updates map[string]int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for name, weight := range updates {
		p, ok := r.providers[name]
		if !ok {
			return fmt.Errorf("provider %s not found", name)
		}

		if weight > 0 {
			r.weights[name] = weight
			p.SetHealthy(true)
		} else {
			delete(r.weights, name)
		}
	}

	return nil
}

// GetHealthyProviders returns all healthy providers sorted by weight
func (r *Router) GetHealthyProviders() []*provider.Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var healthy []*provider.Provider
	for _, p := range r.providers {
		if p.IsHealthy() && r.weights[p.Name()] > 0 {
			healthy = append(healthy, p)
		}
	}

	// Sort by weight descending
	for i := 0; i < len(healthy)-1; i++ {
		for j := i + 1; j < len(healthy); j++ {
			if healthy[j].Weight() > healthy[i].Weight() {
				healthy[i], healthy[j] = healthy[j], healthy[i]
			}
		}
	}

	return healthy
}

// GetBestProvider returns the provider with the highest weight
func (r *Router) GetBestProvider() *provider.Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var best *provider.Provider
	var maxWeight int

	for _, p := range r.providers {
		if p.IsHealthy() && p.Weight() > maxWeight {
			best = p
			maxWeight = p.Weight()
		}
	}

	return best
}

// CalculateDistribution calculates the ideal traffic distribution
func (r *Router) CalculateDistribution() map[string]float64 {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var totalWeight int
	weights := make(map[string]int)
	for name, w := range r.weights {
		if w > 0 && r.providers[name].IsHealthy() {
			weights[name] = w
			totalWeight += w
		}
	}

	if totalWeight == 0 {
		return nil
	}

	distribution := make(map[string]float64)
	for name, w := range weights {
		distribution[name] = float64(w) / float64(totalWeight)
	}

	return distribution
}

// GetTotalWeight returns the total weight of all enabled providers
func (r *Router) GetTotalWeight() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	total := 0
	for _, w := range r.weights {
		total += w
	}
	return total
}

// RoundFloat rounds a float64 to the specified precision
func RoundFloat(x float64, precision int) float64 {
	ratio := math.Pow10(precision)
	return math.Round(x*ratio) / ratio
}