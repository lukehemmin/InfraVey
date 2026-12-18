SHELL := /usr/bin/env bash
COMPOSE ?= docker compose
TLS_NAMES ?=

.PHONY: help init check-secrets up down restart logs ps build test-go test-web test

help:
	@echo "InfraVey commands:"
	@echo "  make init [TLS_NAMES='host 192.0.2.10']  Generate missing local secrets and TLS certificates"
	@echo "  make up                                  Validate secrets, build if needed, and start services"
	@echo "  make down                                Stop Compose services (preserves volumes and secrets)"
	@echo "  make restart                             Restart Compose services"
	@echo "  make logs                                Follow Compose logs"
	@echo "  make ps                                  Show Compose service status"
	@echo "  make build                               Build core, agent, and web Docker images"
	@echo "  make test                                Run Go and web test suites"

init:
	@./deployments/init.sh $(if $(TLS_NAMES),--tls-names "$(TLS_NAMES)",)

check-secrets:
	@./deployments/check-secrets.sh

up: check-secrets
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down

restart: check-secrets
	$(COMPOSE) restart

logs:
	$(COMPOSE) logs -f

ps:
	$(COMPOSE) ps

build:
	go build ./core/cmd/infravey
	go build -o infravey-agent ./agent
	$(COMPOSE) build

test-go:
	go test -race ./...

test-web:
	cd apps/web && npm test

test: test-go test-web
