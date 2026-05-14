# AI Inference Gateway

[![Go Version](https://img.shields.io/github/go-mod/go-version/arch下沉/ai-inference-gateway)](https://github.com/arch下沉/ai-inference-gateway)
[![License](https://img.shields.io/github/license/arch下沉/ai-inference-gateway)](LICENSE)
[![Docker](https://img.shields.io/docker/pulls/ai-inference-gateway.svg)](https://hub.docker.com/r/ai-inference-gateway)

A high-performance distributed gateway for LLM inference with intelligent routing, fallback, caching, and rate limiting.

## Features

- **Weighted Dynamic Routing**: Distribute traffic across multiple LLM providers (DeepSeek, OpenAI, Ollama, etc.)
- **Automatic Fallback**: Circuit breaker pattern with automatic failover when providers fail
- **Prompt Caching**: Semantic-level caching to reduce duplicate API calls
- **Streaming Support**: Server-Sent Events (SSE) for real-time responses
- **Multi-tenant Rate Limiting**: Token bucket rate limiting per API key with second-level precision
- **Observability**: OpenTelemetry integration with Prometheus metrics

## Architecture

```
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
└───────────────┘       └───────────────┘       └───────────────┘
```

## Quick Start

### Using Docker

```bash
# Build
docker build -t ai-inference-gateway .

# Run
docker run -p 8080:8080 \
  -e DEEPSEEK_API_KEY=your-deepseek-key \
  -e OPENAI_API_KEY=your-openai-key \
  -v $(pwd)/config.yaml:/app/config.yaml \
  ai-inference-gateway
```

### From Source

```bash
# Prerequisites: Go 1.21+
go mod download
go build -o ai-inference-gateway ./cmd/server
./ai-inference-gateway config.yaml
```

## Configuration

Edit `config.yaml`:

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
  default_rate: 1000
  default_burst: 100

cache:
  enabled: true
  redis_url: "redis://localhost:6379"
  ttl_seconds: 3600
  max_entries: 10000
```

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| POST | /v1/chat/completions | Proxy chat completion request |
| GET | /health | Health check |
| GET | /metrics | Prometheus metrics |
| POST | /admin/routes/weights | Update routing weights |
| GET | /admin/providers | List provider status |
| POST | /admin/cache/clear | Clear cache |

## Example Usage

### Chat Completion

```bash
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer YOUR-API-KEY" \
  -d '{
    "model": "deepseek-chat",
    "messages": [
      {"role": "system", "content": "You are a helpful assistant."},
      {"role": "user", "content": "Hello!"}
    ],
    "temperature": 0.7
  }'
```

### Streaming Response

```bash
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer YOUR-API-KEY" \
  -d '{
    "model": "deepseek-chat",
    "messages": [{"role": "user", "content": "Count to 5"}],
    "stream": true
  }'
```

### Update Weights

```bash
curl -X POST http://localhost:8080/admin/routes/weights \
  -H "Content-Type: application/json" \
  -d '{
    "weights": {
      "deepseek": 50,
      "openai": 50
    }
  }'
```

## Metrics

Prometheus metrics are available at `/metrics`:

- `requests_total` - Total requests by status and provider
- `request_latency_seconds` - Request latency histogram
- `rate_limit_exceeded` - Rate limit rejections

## Architecture Highlights

### Traffic Distribution
Weighted round-robin with health checks ensures traffic goes to healthy providers first.

### Circuit Breaker
When a provider fails 5 times consecutively, it enters "open" state and traffic is diverted to alternatives.

### Token Bucket Rate Limiting
Per-tenant rate limiting using Redis for distributed state, with local fallback.

### Prompt Caching
Hash-based cache keys with configurable TTL reduce API calls for identical prompts.

## Tech Stack

- **Go 1.21+**: High-performance backend
- **Gin**: HTTP web framework
- **Redis**: Distributed rate limiting and caching
- **OpenTelemetry**: Observability
- **Prometheus**: Metrics

## Contributing

Contributions are welcome! Please open an issue or submit a PR.

## License

MIT License - see [LICENSE](LICENSE) for details.