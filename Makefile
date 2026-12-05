.PHONY: help run build fmt vet test test-integration test-all migrate up up-search down logs tidy

help: ## Show available commands
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-18s %s\n", $$1, $$2}'

run: ## Run the API locally (needs SQL Server and Redis, see .env.example)
	go run ./cmd/api

build: ## Build the production binary into bin/api
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/api ./cmd/api

fmt: ## Format all Go files
	gofmt -w .

vet: ## Run go vet (including integration test files)
	go vet -tags integration ./...

test: ## Run unit tests (no external services needed)
	go test -race -count=1 ./...

test-integration: ## Run integration tests (needs SQL Server; set TEST_SEARCH_URL to include search)
	go test -tags integration -race -count=1 ./tests/...

test-all: test test-integration ## Run every test

migrate: ## Apply database migrations and exit
	go run ./cmd/api -migrate-only

up: ## Start API, SQL Server and Redis with Docker Compose
	docker compose up --build -d

up-search: ## Start Redis, Elasticsearch and Kibana for `go run` with SEARCH_ENGINE=elastic
	docker compose --profile search up -d redis elasticsearch kibana

down: ## Stop the Docker Compose stack
	docker compose down

logs: ## Follow API logs
	docker compose logs -f api

tidy: ## Tidy go.mod and go.sum
	go mod tidy
