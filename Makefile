# load .env so every target can use the same settings
ifneq (,$(wildcard .env))
include .env
export
endif

GOOSE = go run github.com/pressly/goose/v3/cmd/goose@v3.30.2

.PHONY: db run build up down migrate-up migrate-down migrate-status migration sqlc admin cert

db: ## start postgres in docker
	docker compose up -d --wait postgres

run: ## run the API on your machine
	go run ./cmd

build:
	go build -o bin/api ./cmd

up: db migrate-up ## start postgres, migrate, then start the API in docker
	docker compose up -d --build api

down:
	docker compose down

migrate-up:
	$(GOOSE) up

migrate-down:
	$(GOOSE) down

migrate-status:
	$(GOOSE) status

migration: ## make migration name=add_carts
	$(GOOSE) create $(name) sql

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

admin: ## make admin email=you@example.com
	@read -s -p "Admin password: " pw; echo; ADMIN_PASSWORD=$$pw go run ./cmd create-admin -email $(email)

cert: ## self-signed certificate for trying HTTPS locally
	mkdir -p certs
	openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=localhost" \
		-keyout certs/key.pem -out certs/cert.pem
	@echo "now set TLS_CERT_FILE=certs/cert.pem and TLS_KEY_FILE=certs/key.pem in .env"
