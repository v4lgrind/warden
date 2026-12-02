VERSION ?= 0.1.0-dev
# web/node_modules can contain Go packages; never let ./... walk into it.
PKGS := ./cmd/... ./internal/... ./web

.PHONY: web build test lint

web:
	cd web && npm ci && npm run build

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/warden ./cmd/warden

test:
	go test $(PKGS)

lint:
	golangci-lint run $(PKGS)
