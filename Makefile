.PHONY: help build run test clean migrate dev migrate-create migrate-drop lint format docker-build docker-up docker-down docker-logs start stop restart docker-clean docker-ps docker-shell-app docker-shell-db docker-logs-app docker-logs-db

help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Available targets:'
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-20s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the application
	@echo "Building..."
	@go build -o bin/dashboard-backend main.go
	@echo "Build complete: bin/dashboard-backend"

run: ## Run the application
	@echo "Starting server..."
	@go run main.go

dev: ## Run with hot-reload locally (requires air: go install github.com/air-verse/air@latest)
	@air -c .air.toml

dev-docker: ## Run with hot-reload in Docker
	@echo "Starting development environment with hot-reload..."
	@docker-compose -f docker-compose.dev.yml up --build
	@echo ""
	@echo "Development server running with hot-reload!"
	@echo "API: http://localhost:8080"
	@echo "Any code changes will automatically restart the server"
	@echo ""
	@echo "To stop: docker-compose -f docker-compose.dev.yml down"

dev-docker-down: ## Stop development environment
	@docker-compose -f docker-compose.dev.yml down

dev-docker-logs: ## Show development logs
	@docker-compose -f docker-compose.dev.yml logs -f app

test: ## Run tests
	@echo "Running tests..."
	@go test -v ./...

test-coverage: ## Run tests with coverage
	@echo "Running tests with coverage..."
	@go test -cover ./...
	@go test -coverprofile=coverage.out ./...
	@go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

deps: ## Download dependencies
	@echo "Downloading dependencies..."
	@go mod download
	@go mod tidy
	@echo "Dependencies updated"


migrate: ## Run database migrations
	@echo "Running migrations..."
	@if docker exec llm-meter-db-dev sh -lc 'exit 0' >/dev/null 2>&1; then \
		echo "Using Docker dev database container: llm-meter-db-dev"; \
		docker exec -i llm-meter-db-dev sh -lc 'psql -v ON_ERROR_STOP=1 --username "$$POSTGRES_USER" --dbname "$$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/init_schema.sql'; \
		docker exec -i llm-meter-db-dev sh -lc 'psql -v ON_ERROR_STOP=1 --username "$$POSTGRES_USER" --dbname "$$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/alter_aggregators_add_possible_values.sql'; \
		docker exec -i llm-meter-db-dev sh -lc 'psql -v ON_ERROR_STOP=1 --username "$$POSTGRES_USER" --dbname "$$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/seed_data.sql'; \
	elif docker exec llm-meter-db sh -lc 'exit 0' >/dev/null 2>&1; then \
		echo "Using Docker database container: llm-meter-db"; \
		docker exec -i llm-meter-db sh -lc 'psql -v ON_ERROR_STOP=1 --username "$$POSTGRES_USER" --dbname "$$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/init_schema.sql'; \
		docker exec -i llm-meter-db sh -lc 'psql -v ON_ERROR_STOP=1 --username "$$POSTGRES_USER" --dbname "$$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/alter_aggregators_add_possible_values.sql'; \
		docker exec -i llm-meter-db sh -lc 'psql -v ON_ERROR_STOP=1 --username "$$POSTGRES_USER" --dbname "$$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/seed_data.sql'; \
	else \
		echo "No Docker DB container found. Falling back to local psql."; \
		psql -v ON_ERROR_STOP=1 -U $${DB_USER:-postgres} -d $${DB_NAME:-llm_meter} -f migrations/init_schema.sql; \
		psql -v ON_ERROR_STOP=1 -U $${DB_USER:-postgres} -d $${DB_NAME:-llm_meter} -f migrations/alter_aggregators_add_possible_values.sql; \
		psql -v ON_ERROR_STOP=1 -U $${DB_USER:-postgres} -d $${DB_NAME:-llm_meter} -f migrations/seed_data.sql; \
	fi
	@echo "Migrations complete"
	@echo "Note: River tables will be auto-migrated by the application on startup"

migrate-create: ## Create database
	@echo "Creating database..."
	@createdb llm_meter
	@echo "Database created"

migrate-drop: ## Drop database
	@echo "Dropping database..."
	@dropdb llm_meter
	@echo "Database dropped"

lint: ## Run linter
	@echo "Running linter..."
	@golangci-lint run
	@echo "Linting complete"

format: ## Format code
	@echo "Formatting code..."
	@go fmt ./...
	@echo "Formatting complete"

# ============================================================================
# Docker Commands
# ============================================================================

start: ## Build and start everything (Docker Compose with seed data)
	@echo "Starting LLM Meter Dashboard..."
	@docker-compose up --build -d
	@echo ""
	@echo "Services are starting up!"
	@echo ""
	@echo "Dashboard API will be available at: http://localhost:8080"
	@echo "PostgreSQL will be available at: localhost:5432"
	@echo ""
	@echo "Waiting for services to be ready..."
	@sleep 5
	@echo ""
	@echo "To view logs: make docker-logs"
	@echo "To stop: make stop"

stop: ## Stop all Docker containers (production)
	@echo "Stopping production services..."
	@docker-compose down
	@echo "Production services stopped"

stop-all: ## Stop all Docker containers (production + dev)
	@echo "Stopping all services..."
	@docker-compose down
	@docker-compose -f docker-compose.dev.yml down
	@echo "All services stopped"

restart: ## Restart all Docker containers
	@echo "Restarting services..."
	@docker-compose restart
	@echo "Services restarted"

clean: ## Clean all Docker resources (containers, images, volumes)
	@echo "WARNING: This will remove ALL containers, images, and volumes for this project!"
	@echo "Press Ctrl+C to cancel, or wait 3 seconds to continue..."
	@sleep 3
	@echo ""
	@echo "Stopping and removing containers..."
	@docker-compose down -v 2>/dev/null || true
	@docker-compose -f docker-compose.dev.yml down -v 2>/dev/null || true
	@echo ""
	@echo "Removing images..."
	@docker rmi dashboard-backend_app 2>/dev/null || true
	@docker rmi $$(docker images -q -f "dangling=true") 2>/dev/null || true
	@echo ""
	@echo "Removing volumes..."
	@docker volume rm dashboard-backend_postgres_data 2>/dev/null || true
	@docker volume rm dashboard-backend_postgres_data_dev 2>/dev/null || true
	@echo ""
	@echo "Cleaning build artifacts..."
	@rm -rf bin/ tmp/ 2>/dev/null || true
	@echo ""
	@echo "Clean complete! All Docker resources removed."

docker-build: ## Build Docker images
	@echo "Building Docker images..."
	@docker-compose build
	@echo "Docker images built"

docker-up: ## Start Docker containers (without rebuild)
	@echo "Starting Docker containers..."
	@docker-compose up -d
	@echo "Containers started"

docker-down: ## Stop and remove Docker containers
	@echo "Stopping and removing containers..."
	@docker-compose down
	@echo "Containers stopped and removed"

docker-logs: ## Show Docker container logs
	@docker-compose logs -f

docker-logs-app: ## Show app container logs only
	@docker-compose logs -f app

docker-logs-db: ## Show database container logs only
	@docker-compose logs -f postgres

docker-ps: ## Show running containers
	@docker-compose ps


docker-shell-app: ## Open shell in app container
	@docker exec -it llm-meter-app sh

docker-shell-db: ## Open psql shell in database
	@docker exec -it llm-meter-db psql -U postgres -d llm_meter

