.PHONY: up down logs migrate-up migrate-down sqlc run-api test tidy

DB_URL ?= postgres://flowsync:flowsync@localhost:55432/flowsync?sslmode=disable

up:
	docker compose up -d

down:
	docker compose down

logs:
	docker compose logs -f

migrate-up:
	go run github.com/pressly/goose/v3/cmd/goose@latest -dir migrations postgres "$(DB_URL)" up

migrate-down:
	go run github.com/pressly/goose/v3/cmd/goose@latest -dir migrations postgres "$(DB_URL)" down

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest generate

run-api:
	go run ./cmd/api

test:
	go test -v ./...

tidy:
	go mod tidy

