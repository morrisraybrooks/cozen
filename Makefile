# Cozen Harness Makefile
# Provides common commands for building, testing, and deploying Cozen

# ============================================================================
# Variables
# ============================================================================
BINARY_NAME := cozen
BUILD_DIR := ./bin
BUILD_DATE := $(shell date +%Y-%m-%dT%H:%M:%SZ)
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
GIT_BRANCH := $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo "unknown")
VERSION := $(shell cat version.txt 2>/dev/null || echo "dev")

# ============================================================================
# Go Commands
# ============================================================================
.PHONY: all build test clean deps lint

all: build test

build: go-build

go-build:
	@echo "Building Cozen..."
	@mkdir -p ${BUILD_DIR}
	CGO_ENABLED=0 GOOS=linux go build -a -ldflags "-s -w -X main.Version=${VERSION} -X main.Commit=${GIT_COMMIT} -X main.Date=${BUILD_DATE}" -o ${BUILD_DIR}/${BINARY_NAME} ./cmd/cozen
	@echo "Build complete: ${BUILD_DIR}/${BINARY_NAME}"

build-local:
	@echo "Building Cozen for local development..."
	go build -o ${BUILD_DIR}/${BINARY_NAME} ./cmd/cozen
	@echo "Build complete: ${BUILD_DIR}/${BINARY_NAME}"

test:
	@echo "Running all tests..."
	go test -race -cover ./...

test-short:
	@echo "Running tests (short mode)..."
	go test -short ./...

test-verbose:
	@echo "Running tests (verbose mode)..."
	go test -v ./...

test-coverage:
	@echo "Running tests with coverage..."
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

clean:
	@echo "Cleaning..."
	rm -rf ${BUILD_DIR}
	rm -f coverage.out coverage.html
	go clean -cache
	@echo "Clean complete"

deps:
	@echo "Downloading dependencies..."
	go mod download
	go mod tidy
	@echo "Dependencies updated"

lint:
	@echo "Running linter..."
	golangci-lint run ./...
	@echo "Lint complete"

fmt:
	@echo "Formatting code..."
	gofmt -w .
	@echo "Format complete"

# ============================================================================
# Docker Commands
# ============================================================================
.PHONY: docker docker-build docker-run docker-stop docker-clean docker-push

docker-build:
	@echo "Building Docker image..."
	docker build -t ${BINARY_NAME}:latest -t ${BINARY_NAME}:${VERSION} .
	@echo "Docker image built: ${BINARY_NAME}:latest"

docker-build-prod:
	@echo "Building production Docker image..."
	docker build -t ${BINARY_NAME}:prod -t ${BINARY_NAME}:${VERSION}-prod .
	@echo "Production Docker image built: ${BINARY_NAME}:prod"

docker-run:
	@echo "Starting Cozen with Docker..."
	docker-compose -f docker-compose.yml -f docker-compose.dev.yml up

docker-run-prod:
	@echo "Starting Cozen in production mode..."
	docker-compose -f docker-compose.yml -f docker-compose.prod.yml up -d

docker-stop:
	@echo "Stopping Cozen containers..."
	docker-compose down

docker-clean:
	@echo "Cleaning Docker containers and volumes..."
	docker-compose down -v --rmi all
	docker system prune -f
	@echo "Docker clean complete"

docker-push:
	@echo "Pushing Docker image..."
	docker push ${BINARY_NAME}:latest
	docker push ${BINARY_NAME}:${VERSION}
	@echo "Docker image pushed"

docker-logs:
	@echo "Showing Docker logs..."
	docker-compose logs -f

# ============================================================================
# Kubernetes Commands
# ============================================================================
.PHONY: k8s k8s-deploy k8s-undeploy k8s-build k8s-push

k8s-build:
	@echo "Building Kubernetes Docker image..."
	docker build -t cozen-harness:latest -t cozen-harness:${VERSION} .
	@echo "Kubernetes Docker image built"

k8s-push:
	@echo "Pushing Kubernetes Docker image..."
	docker push cozen-harness:latest
	docker push cozen-harness:${VERSION}
	@echo "Kubernetes Docker image pushed"

k8s-deploy:
	@echo "Deploying to Kubernetes..."
	kubectl apply -f k8s/
	@echo "Kubernetes deployment complete"

k8s-deploy-helm:
	@echo "Deploying to Kubernetes with Helm..."
	helm upgrade --install cozen ./k8s/helm/cozen -n cozen --create-namespace
	@echo "Helm deployment complete"

k8s-undeploy:
	@echo "Undeploying from Kubernetes..."
	kubectl delete -f k8s/
	@echo "Kubernetes undeployment complete"

k8s-undeploy-helm:
	@echo "Undeploying from Kubernetes with Helm..."
	helm uninstall cozen -n cozen
	@echo "Helm undeployment complete"

k8s-logs:
	@echo "Showing Kubernetes logs..."
	kubectl logs -f deployment/cozen -n cozen

k8s-dashboard:
	@echo "Starting Kubernetes dashboard..."
	kubectl port-forward -n kubernetes-dashboard service/kubernetes-dashboard 8080:80

# ============================================================================
# Database Commands
# ============================================================================
.PHONY: db db-init db-migrate db-seed db-backup db-restore

db-init:
	@echo "Initializing database..."
	@mkdir -p scripts
	@echo "-- Create database schema" > scripts/init-db.sql
	# Add your database initialization SQL here
	@echo "Database initialization script created"

db-migrate:
	@echo "Running database migrations..."
	# Add your migration commands here
	@echo "Migrations complete"

db-seed:
	@echo "Seeding database..."
	# Add your seed commands here
	@echo "Database seeded"

# ============================================================================
# Utility Commands
# ============================================================================
.PHONY: run run-dev run-prod version

run:
	@echo "Running Cozen..."
	go run ./cmd/cozen

run-dev:
	@echo "Running Cozen in development mode..."
	ENVIRONMENT=development go run ./cmd/cozen

run-prod:
	@echo "Running Cozen in production mode..."
	ENVIRONMENT=production go run ./cmd/cozen

version:
	@echo "Cozen Version: ${VERSION}"
	@echo "Git Commit: ${GIT_COMMIT}"
	@echo "Git Branch: ${GIT_BRANCH}"
	@echo "Build Date: ${BUILD_DATE}"

# ============================================================================
# Documentation Commands
# ============================================================================
.PHONY: docs docs-serve

docs:
	@echo "Building documentation..."
	# Add your documentation build commands here
	@echo "Documentation built"

docs-serve:
	@echo "Serving documentation..."
	# Add your documentation serve commands here
	@echo "Documentation server started"

# ============================================================================
# Cleanup
# ============================================================================
.PHONY: reset

reset:
	@echo "Resetting Cozen..."
	make clean
	make docker-clean
	@echo "Reset complete"
