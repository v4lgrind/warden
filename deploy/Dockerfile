# syntax=docker/dockerfile:1

# 1. Build the web app.
# Both build stages run on the builder's own platform; Go cross-compiles for the target.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build-only

# 2. Build the Go binary with the app embedded (no cgo: static binary).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/embed.go
COPY --from=web /src/web/dist web/dist
ARG VERSION=0.1.0-dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/warden ./cmd/warden

# 3. Minimal runtime image.
FROM gcr.io/distroless/static-debian12
COPY --from=go /out/warden /warden
# Starts as root only to join the Docker socket's group, then runs as 1000 (cmd/warden/privileges.go).
# Mount a host folder here; Warden finds its host path through Docker.
ENV WARDEN_DATA_DIR=/data
EXPOSE 8080
ENTRYPOINT ["/warden"]
