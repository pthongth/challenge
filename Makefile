.PHONY: dev build test coverage proto swagger up down

BIN := bin/api

include .env
export

dev:
	docker compose up -d mongo
	go run ./cmd/api

build:
	go build -o $(BIN) ./cmd/api

test:
	go test ./...

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out
	go tool cover -html=coverage.out -o coverage.html

proto:
	protoc --proto_path=proto \
		--go_out=. --go_opt=module=backend-challenge \
		--go-grpc_out=. --go-grpc_opt=module=backend-challenge \
		proto/user/v1/user.proto

swagger:
	swag init -g cmd/api/main.go -o docs/swagger --outputTypes json,yaml

up:
	docker compose up

down:
	docker compose down -v
