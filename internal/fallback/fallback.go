package fallback

import (
	"context"
	"fmt"
	"sync"
	"time"

	"ai-inference-gateway/internal/provider"
)

type FallbackManager struct {
	mu          sync.RWMutex
	providers   []*provider.Provider
	failures    map[string]*CircuitBreaker
	timeout    time.Duration
	maxRetries  int
}

type CircuitBreaker struct {
	mu             sync.Mutex
	state         State
	failures     int
	lastFailure  time.Time
	successes    int
}

type State int

const (
	StateClosed State = iota
	StateOpen
	StateHalfOpen
)

func NewFallbackManager(providers []*provider.Provider) *FallbackManager {
	failures := make(map[string]*CircuitBreaker)
	for _, p := range providers {
		failures[p.Name()] = &CircuitBreaker{
			state: StateClosed,
		}
	}

	return &FallbackManager{
		providers: providers,
		failures:   failures,
		timeout:   30 * time.Second,
		maxRetries: 3,
	}
}

func (fm *FallbackManager) ExecuteWithFallback(
	ctx context.Context,
	fn func(p *provider.Provider) (interface{}, error),
) (interface{}, *provider.Provider, error) {
	var lastErr error

	for i, p := range fm.providers {
		if !fm.canExecute(p.Name()) {
			continue
		}

		result, err := fn(p)
		if err == nil {
			fm.recordSuccess(p.Name())
			return result, p, nil
		}

		lastErr = err
		fm.recordFailure(p.Name())

		// Try next provider
		if i < len(fm.providers)-1 {
			continue
		}
	}

	// All providers failed, return error with last provider
	if lastErr != nil {
		return nil, fm.providers[len(fm.providers)-1], lastErr
	}

	return nil, nil, fmt.Errorf("no providers available")
}

func (fm *FallbackManager) canExecute(name string) bool {
	cb, ok := fm.failures[name]
	if !ok {
		return true
	}

	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		return true
	case StateOpen:
		if time.Since(cb.lastFailure) > fm.timeout {
			cb.state = StateHalfOpen
			return true
		}
		return false
	case StateHalfOpen:
		return true
	}

	return true
}

func (fm *FallbackManager) recordFailure(name string) {
	cb, ok := fm.failures[name]
	if !ok {
		return
	}

	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.failures++
	cb.lastFailure = time.Now()

	if cb.state == StateHalfOpen || cb.failures >= 5 {
		cb.state = StateOpen
	}
}

func (fm *FallbackManager) recordSuccess(name string) {
	cb, ok := fm.failures[name]
	if !ok {
		return
	}

	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.successes++
	cb.failures = 0

	if cb.state == StateHalfOpen && cb.successes >= 2 {
		cb.state = StateClosed
		cb.successes = 0
	}
}

func (fm *FallbackManager) GetState(name string) State {
	cb, ok := fm.failures[name]
	if !ok {
		return StateClosed
	}

	cb.mu.Lock()
	defer cb.mu.Unlock()

	return cb.state
}

func (fm *FallbackManager) Reset(name string) {
	cb, ok := fm.failures[name]
	if !ok {
		return
	}

	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.state = StateClosed
	cb.failures = 0
	cb.successes = 0
}

func (fm *FallbackManager) GetStatus() map[string]string {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	status := make(map[string]string)
	for name, cb := range fm.failures {
		cb.mu.Lock()
		status[name] = fmt.Sprintf("state=%d,failures=%d", cb.state, cb.failures)
		cb.mu.Unlock()
	}
	return status
}

func (s State) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return "unknown"
	}
}