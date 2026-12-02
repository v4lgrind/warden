VERSION ?= 0.1.0-dev

.PHONY: web build test lint

web:
	cd web && npm ci && npm run build

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/warden ./cmd/warden

test:
	go test ./...

lint:
	golangci-lint run
