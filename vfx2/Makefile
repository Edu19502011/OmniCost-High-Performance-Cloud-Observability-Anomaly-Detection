.PHONY: help build run test lint docker-up docker-down clean

help: ## Mostra esta mensagem de ajuda
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: ## Compila o binário
	@echo "Building..."
	@go build -o bin/cost-api ./cmd/server

run: ## Executa localmente
	@echo "Running..."
	@go run ./cmd/server

test: ## Executa testes
	@echo "Running tests..."
	@go test -v -race -coverprofile=coverage.out ./...

test-coverage: test ## Gera relatório de cobertura
	@go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

lint: ## Executa linter
	@echo "Running linter..."
	@golangci-lint run

docker-up: ## Inicia todos os serviços
	@echo "Starting services..."
	@docker-compose up -d

docker-down: ## Para todos os serviços
	@echo "Stopping services..."
	@docker-compose down

docker-logs: ## Mostra logs dos serviços
	@docker-compose logs -f

docker-rebuild: ## Reconstrói e reinicia serviços
	@echo "Rebuilding services..."
	@docker-compose up -d --build

clean: ## Limpa arquivos gerados
	@echo "Cleaning..."
	@rm -rf bin/
	@rm -f coverage.out coverage.html

deps: ## Instala dependências
	@echo "Installing dependencies..."
	@go mod download
	@go mod tidy

vault-setup: ## Configura Vault com secrets de exemplo
	@echo "Setting up Vault..."
	@docker-compose exec vault vault kv put secret/cloud-providers/aws \
		bucket_name="example-bucket" \
		report_path="cur-reports/" \
		access_key_id="AKIA..." \
		secret_access_key="..."

clickhouse-shell: ## Abre shell do ClickHouse
	@docker-compose exec clickhouse clickhouse-client

redis-cli: ## Abre Redis CLI
	@docker-compose exec redis redis-cli

metrics: ## Mostra métricas Prometheus
	@curl -s http://localhost:8080/metrics | grep cost_

health: ## Verifica health dos serviços
	@echo "API Health:"
	@curl -s http://localhost:8080/health | jq .
	@echo "\nAPI Readiness:"
	@curl -s http://localhost:8080/ready | jq .

benchmark: ## Executa benchmarks
	@echo "Running benchmarks..."
	@go test -bench=. -benchmem ./...

dev: docker-up ## Ambiente de desenvolvimento completo
	@echo "Development environment ready!"
	@echo "API: http://localhost:8080"
	@echo "Grafana: http://localhost:3000"
	@echo "Prometheus: http://localhost:9090"
	@echo "ClickHouse: http://localhost:8123"
