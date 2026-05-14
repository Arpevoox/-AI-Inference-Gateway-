# Makefile for AI Inference Gateway

.PHONY: build test clean run docker-build docker-run lint fmt

# Build the binary
build:
	go build -o ai-inference-gateway ./cmd/server

# Run tests
test:
	go test -v ./...

# Run tests with coverage
test-cover:
	go test -v -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

# Clean build artifacts
clean:
	rm -f ai-inference-gateway
	rm -f coverage.out

# Run the server
run: build
	./ai-inference-gateway config.yaml

# Run with custom config
run-config: build
	./ai-inference-gateway $(CONFIG)

# Docker build
docker-build:
	docker build -t ai-inference-gateway .

# Docker run
docker-run:
	docker run -p 8080:8080 \
		-e DEEPSEEK_API_KEY \
		-e OPENAI_API_KEY \
		-v $(pwd)/config.yaml:/app/config.yaml \
		ai-inference-gateway

# Run linter
lint:
	golangci-lint run

# Format code
fmt:
	go fmt ./...
	go mod tidy

# Install dependencies
deps:
	go mod download
	go mod verify

# Show help
help:
	@echo "Available targets:"
	@echo "  build        - Build the binary"
	@echo "  test        - Run tests"
	@echo "  test-cover  - Run tests with coverage"
	@echo "  clean      - Clean build artifacts"
	@echo "  run        - Run the server"
	@echo "  run-config - Run with custom config"
	@echo "  docker-build - Build Docker image"
	@echo "  docker-run  - Run Docker container"
	@echo "  lint       - Run linter"
	@echo "  fmt        - Format code"
	@echo "  deps       - Install dependencies"