.DEFAULT_GOAL := help

.PHONY: help quickstart start stop clean logs unit integration lint docker-build

help: ## Show available commands
	@awk 'BEGIN {FS = ":.*## "; printf "Usage: make <command>\n\n"} /^[a-zA-Z_-]+:.*## / {printf "  %-16s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

quickstart: ## Run the development server on http://127.0.0.1:10001
	@echo "go-pdf: http://127.0.0.1:10001 (health: /healthz, logs: stdout)"
	go run ./server

start: ## Build and start Docker in the background
	docker compose up -d --build server
	@echo "go-pdf: http://127.0.0.1:10001"
	@echo "Health: curl http://127.0.0.1:10001/healthz"
	@echo "Logs: docker compose logs -f server"

stop: ## Stop and remove Docker containers and networks
	docker compose down --remove-orphans

clean: ## Fully stop and clean the local Docker environment
	docker compose down --volumes --remove-orphans
	rm -f gopdf_server gopdf_cli

logs: ## Follow Docker service logs
	docker compose logs -f server

unit: ## Run unit tests
	go test ./...

integration: ## Run Linux process lifecycle tests in Docker
	docker compose run --rm --build tests go test -tags=integration -v -timeout=3m ./integration

lint: ## Run golangci-lint
	golangci-lint run

docker-build: ## Build the production Docker image
	docker build -t go-pdf:local .
