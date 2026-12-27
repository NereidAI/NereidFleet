# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

# Optional local build acceleration: copy local.mk.example to local.mk
# (git-ignored) and set regional proxy/mirror endpoints there. A missing
# file means a pristine direct-internet build, as used by CI.
-include local.mk

.DEFAULT_GOAL := help

# Defaults to the toolchain's current GOPROXY; local.mk may override.
GOPROXY ?= $(shell go env GOPROXY)
export GOPROXY

REGISTRY ?= ghcr.io/nereidai
IMAGE_NAME ?= nereidfleet-backend
FRONTEND_IMAGE_NAME ?= nereidfleet-frontend
# No VERSION file: the git tag is the single version source. On an exact v*
# tag checkout use its bare SemVer (v0.0.1 -> 0.0.1); any other checkout
# builds the rolling dev channel 0.0.0-dev. CI may inject VERSION.
VERSION ?= $(shell ref=$$(git describe --tags --exact-match 2>/dev/null) && echo "$${ref#v}" || echo 0.0.0-dev)
TAG ?= $(VERSION)
GIT_SHA ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TS ?= $(shell date -u +%Y%m%d-%H%M)
IMAGE ?= $(REGISTRY)/$(IMAGE_NAME):$(TAG)
FRONTEND_IMAGE ?= $(REGISTRY)/$(FRONTEND_IMAGE_NAME):$(TAG)
RELEASE ?= nereidfleet
NAMESPACE ?= nereidfleet
CHART_DIR ?= deploy/helm/nereidfleet
VALUES ?=
TEST_VALUES ?= $(CHART_DIR)/values-example.yaml
COMPOSE_FILE ?= deploy/compose/docker-compose.dev.yml
HELM_ARGS ?=
NPM_REGISTRY ?=

BINARY := nereidfleet-api
LDFLAGS := -ldflags "-X github.com/nereidai/nereidfleet/internal/version.Version=$(VERSION) -X github.com/nereidai/nereidfleet/internal/version.GitSHA=$(GIT_SHA)"

.PHONY: help build build-local clean test test-cover vet lint fmt verify \
	image image-frontend helm-lint helm-template helm-package install uninstall \
	dev-up dev-down dev-logs

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-14s %s\n", $$1, $$2}'

build: ## Build the API binary for linux/amd64
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(BINARY) ./cmd/nereidfleet-api

build-local: ## Build the API binary for the host platform
	CGO_ENABLED=0 go build $(LDFLAGS) -o $(BINARY) ./cmd/nereidfleet-api

clean: ## Remove local build artifacts
	rm -f $(BINARY) coverage.out coverage.html
	rm -rf dist

test: ## Run Go tests
	go test ./...

test-cover: ## Run Go tests with coverage report
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

vet: ## Run go vet
	go vet ./...

lint: ## Run golangci-lint
	golangci-lint run --timeout=120s

fmt: ## Format Go sources
	gofmt -w cmd internal

verify: ## Pre-commit gate: gofmt, vet, tests, and chart validation
	@unformatted="$$(gofmt -l cmd internal)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed on:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go test ./...
	@if command -v helm >/dev/null 2>&1; then \
		helm lint $(CHART_DIR) -f $(or $(VALUES),$(TEST_VALUES)) && \
		helm template $(RELEASE) $(CHART_DIR) -f $(or $(VALUES),$(TEST_VALUES)) >/dev/null && \
		echo "helm lint/template OK"; \
	else \
		echo "helm not installed; skipping chart checks"; \
	fi

image: ## Build and tag the API image locally (no push)
	docker build -f deploy/images/backend/Dockerfile \
		--build-arg VERSION=$(VERSION) \
		--build-arg GIT_SHA=$(GIT_SHA) \
		--build-arg BUILD_DATE=$(shell date -u +%Y-%m-%dT%H:%M:%SZ) \
		--build-arg GOPROXY="$(GOPROXY)" \
		-t $(IMAGE) \
		-t $(REGISTRY)/$(IMAGE_NAME):$(VERSION)-$(BUILD_TS) \
		-t $(REGISTRY)/$(IMAGE_NAME):$(VERSION)-$(GIT_SHA) .

image-frontend: ## Build and tag the web console image locally (no push)
	docker build -f deploy/images/frontend/Dockerfile \
		--build-arg VERSION=$(VERSION) \
		--build-arg GIT_SHA=$(GIT_SHA) \
		--build-arg BUILD_DATE=$(shell date -u +%Y-%m-%dT%H:%M:%SZ) \
		--build-arg VITE_APP_VERSION=$(VERSION) \
		--build-arg NPM_REGISTRY="$(NPM_REGISTRY)" \
		-t $(FRONTEND_IMAGE) \
		-t $(REGISTRY)/$(FRONTEND_IMAGE_NAME):$(VERSION)-$(BUILD_TS) \
		-t $(REGISTRY)/$(FRONTEND_IMAGE_NAME):$(VERSION)-$(GIT_SHA) .

helm-lint: ## Lint the Helm chart (uses operator VALUES or values-example.yaml)
	helm lint $(CHART_DIR) -f $(or $(VALUES),$(TEST_VALUES))

helm-template: ## Render the Helm chart templates (uses operator VALUES or values-example.yaml)
	helm template $(RELEASE) $(CHART_DIR) -f $(or $(VALUES),$(TEST_VALUES)) $(HELM_ARGS) >/dev/null

helm-package: ## Package the chart into dist/charts for offline redistribution
	mkdir -p dist/charts
	helm package $(CHART_DIR) --version $(VERSION) --app-version $(VERSION) -d dist/charts

install: ## Install/upgrade the chart with an explicit operator VALUES file
	@test -n "$(VALUES)" || (echo "VALUES=<site-values.yaml> is required" && exit 1)
	helm upgrade --install $(RELEASE) $(CHART_DIR) -n $(NAMESPACE) --create-namespace -f $(VALUES) $(HELM_ARGS)

uninstall: ## Uninstall the Helm release
	helm uninstall $(RELEASE) -n $(NAMESPACE)

dev-up: ## Start the local dev compose stack (PostgreSQL, API, web; non-production)
	docker compose -f $(COMPOSE_FILE) up -d --build

dev-down: ## Stop the local dev compose stack
	docker compose -f $(COMPOSE_FILE) down

dev-logs: ## Follow logs from the local dev compose stack
	docker compose -f $(COMPOSE_FILE) logs -f
