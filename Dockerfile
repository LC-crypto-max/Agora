# syntax=docker/dockerfile:1

# --- Stage 1: Static Linux Binary Build ---
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

WORKDIR /src
RUN apk add --no-cache ca-certificates tzdata

ENV GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/agora .

# --- Stage 2: Minimal Non-Root Alpine Runtime ---
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 agora

WORKDIR /app
COPY --from=builder /out/agora /app/agora

ENV TZ=Asia/Shanghai
ENV AGORA_ADDR=0.0.0.0:8080
ENV AGORA_ALLOW_NON_LOOPBACK=1

USER agora
EXPOSE 8080

ENTRYPOINT ["/app/agora"]
