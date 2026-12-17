VERSION ?= 0.1.0-dev
# web/node_modules can contain Go packages; never let ./... walk into it.
PKGS := ./cmd/... ./internal/... ./web

.PHONY: web build test lint clean-check integration

web:
	cd web && npm ci && npm run build

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/warden ./cmd/warden

test:
	go test $(PKGS)

lint:
	golangci-lint run $(PKGS)
	golangci-lint run --build-tags integration $(PKGS)

# Build and test from a clean export of HEAD (no prior web build), as CI does.
clean-check:
	rm -rf .clean-check && mkdir .clean-check && git archive HEAD | tar -x -C .clean-check
	cd .clean-check && go vet $(PKGS) && go test $(PKGS)
	rm -rf .clean-check

# Real Docker required (busybox + a real Minecraft server).
integration:
	go test -tags integration -parallel 2 -timeout 25m ./internal/...
