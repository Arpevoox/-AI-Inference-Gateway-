# AI Inference Gateway - Specification Document

## 1. Project Overview

**Project Name:** ai-inference-gateway
**Type:** High-performance API Gateway for LLM (Large Language Model) inference
**Core Functionality:** A distributed gateway that sits between business applications and multiple LLM APIs (DeepSeek, GPT-5, Ollama, etc.), providing intelligent routing, fallback, caching, and rate limiting.
**Target Users:** ML Engineers, DevOps, and Architects deploying LLM in production environments

---

## 2. Architecture Overview

```
┌─────────────────────────────────────────────────────────────────┐
│                        Client Requests                          │
└─────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌─────────────────────────────────────────────────────────────────┐
│                    AI Inference Gateway                         │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐               │
│  │  Router    │  │  Rate       │  │  Cache      │               │
│  │  (Weight) │  │  Limiter    │  │  Manager    │               │
│  └─────────────┘  └─────────────┘  └─────────────┘               │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐               │
│  │  Fallback   │  │  Streaming  │  │  Observab.  │               │
│  │  Manager   │  │  Handler    │  │  (OTel)     │               │
│  └─────────────┘  └─────────────┘  └─────────────┘               │
└─────────────────────────────────────────────────────────────────┘
                                │
        ┌───────────────────────┼───────────────────────┐
        ▼                       ▼                       ▼
┌───────────────┐       ┌───────────────┐       ┌───────────────┐
│  DeepSeek    │       │   GPT-5      │       │   Ollama      │
│  API         │       │   API        │       │   (Local)    │
└───────────────┘       └───────────────┘       └───────────────┘
```

---

## 3. Functionality Specification

### 3.1 Dynamic Routing with Weights
- Support multiple backend providers (DeepSeek, OpenAI, Ollama, etc.)
- Configure provider weights for traffic distribution (e.g., 70% DeepSeek, 30% GPT-5)
- HTTP POST endpoint to update weights dynamically without restart
- Health check endpoint to monitor provider status

### 3.2 Automatic Fallback
- Monitor each provider's health status
- When primary provider fails, automatically route to fallback
- Configurable retry logic with exponential backoff
- Circuit breaker pattern to prevent cascade failures

### 3.3 Prompt Caching (Semantic-level)
- Cache requests based on semantic similarity (not exact match)
- Use embedding-based similarity for cache key
- Configurable TTL and cache size limits
- Support for both exact match and fuzzy match caching

### 3.4 Streaming Response (Chunked)
- Support Server-Sent Events (SSE) for streaming
- Buffer and batch small tokens for optimal throughput
- Configurable chunk size and flush intervals

### 3.5 Multi-tenant Rate Limiting
- Per-API-Key token bucket rate limiting
- Second-level precision for token counting
- Redis-based distributed rate limiting
- Support for burst allowance and rate configuration

### 3.6 Observability
- OpenTelemetry integration for metrics, traces, and logs
- Prometheus-compatible metrics endpoint
- Structured logging with request context

---

## 4. API Specification

### 4.1 Core Endpoints

| Method | Path | Description |
|--------|------|-------------|
| POST | /v1/chat/completions | Proxy chat completion request |
| GET | /health | Health check endpoint |
| GET | /metrics | Prometheus metrics endpoint |
| POST | /admin/routes/weights | Update routing weights |
| GET | /admin/providers | List provider status |
| POST | /admin/cache/clear | Clear cache (optional) |

### 4.2 Request Format (OpenAI-compatible)
```json
{
  "model": "gpt-4",
  "messages": [
    {"role": "system", "content": "You are a helpful assistant."},
    {"role": "user", "content": "Hello!"}
  ],
  "temperature": 0.7,
  "max_tokens": 1000,
  "stream": false
}
```

### 4.3 Response Format
```json
{
  "id": "chatcmpl-123",
  "object": "chat.completion",
  "created": 1677652288,
  "model": "gpt-4",
  "choices": [
    {
      "index": 0,
      "message": {"role": "assistant", "content": "Hello!"},
      "finish_reason": "stop"
    }
  ],
  "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
}
```

---

## 5. Configuration

All configuration via `config.yaml`:

```yaml
server:
  host: "0.0.0.0"
  port: 8080

providers:
  - name: "deepseek"
    api_base: "https://api.deepseek.com/v1"
    api_key: "${DEEPSEEK_API_KEY}"
    weight: 70
    enabled: true
  - name: "openai"
    api_base: "https://api.openai.com/v1"
    api_key: "${OPENAI_API_KEY}"
    weight: 30
    enabled: true
  - name: "ollama"
    api_base: "http://localhost:11434/v1"
    api_key: "ollama"
    weight: 0
    enabled: true

rate_limit:
  enabled: true
  redis_url: "redis://localhost:6379"
  default_rate: 1000    # tokens per second
  default_burst: 100    # burst allowance

cache:
  enabled: true
  redis_url: "redis://localhost:6379"
  ttl_seconds: 3600
  max_entries: 10000

observability:
  otel_endpoint: "localhost:4317"
  service_name: "ai-inference-gateway"
```

---

## 6. Technical Implementation

### 6.1 Technology Stack
- **Language:** Go 1.21+
- **Web Framework:** Gin
- **Rate Limiting:** Redis + Token Bucket algorithm
- **Caching:** Redis with semantic hashing
- **Observability:** OpenTelemetry, Prometheus

### 6.2 Key Components
1. **Router:** Weighted round-robin with health checking
2. **FallbackManager:** Circuit breaker + automatic failover
3. **CacheManager:** Semantic cache with embedding similarity
4. **RateLimiter:** Token bucket with per-tenant limits
5. **StreamingHandler:** SSE with chunked buffering
6. **MetricsExporter:** OpenTelemetry + Prometheus

### 6.3 Project Structure
```
ai-inference-gateway/
├── cmd/
│   └── server/
���       └── main.go
├── internal/
│   ├── config/
│   │   └── config.go
│   ├── handler/
│   │   ├── chat.go
│   │   ├── admin.go
│   │   └── metrics.go
│   ├── middleware/
│   │   └── rate_limiter.go
│   ├── router/
│   │   └── router.go
│   ├── cache/
│   │   └── cache.go
│   ├── fallback/
│   │   └── fallback.go
│   └── provider/
│       └── provider.go
├── pkg/
│   └── utils/
│       └── utils.go
├── config.yaml
├── go.mod
├── go.sum
└── README.md
```

---

## 7. Acceptance Criteria

### 7.1 Functional Requirements
- [ ] Gateway accepts OpenAI-compatible chat completion requests
- [ ] Weighted routing distributes traffic to configured providers
- [ ] Automatic fallback when primary provider fails
- [ ] Prompt caching reduces duplicate API calls
- [ ] Streaming responses work correctly
- [ ] Per-tenant rate limiting with second-level precision

### 7.2 Non-functional Requirements
- [ ] Request latency < 100ms overhead (excluding LLM inference)
- [ ] Supports 10,000+ concurrent connections
- [ ] Graceful shutdown with in-flight request completion
- [ ] Structured logging with request correlation IDs

### 7.3 Observability Requirements
- [ ] Prometheus metrics at /metrics endpoint
- [ ] Distributed tracing via OpenTelemetry
- [ ] Health checks for all providers at /health endpoint

---

## 8. Deployment

### 8.1 Docker Build
```bash
docker build -t ai-inference-gateway .
docker run -p 8080:8080 -v $(pwd)/config.yaml:/app/config.yaml ai-inference-gateway
```

### 8.2 Environment Variables
- `DEEPSEEK_API_KEY`: DeepSeek API key
- `OPENAI_API_KEY`: OpenAI API key
- `REDIS_URL`: Redis connection string (optional, for rate limiting/caching)