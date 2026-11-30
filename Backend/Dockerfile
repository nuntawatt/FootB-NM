# Stage 1: Build binary
FROM golang:1.24-alpine AS builder

WORKDIR /app

ENV GOTOOLCHAIN=auto

# Install build dependencies
RUN apk add --no-cache git ca-certificates

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and build statically linked binary
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /app/api ./cmd/api

# Stage 2: Production Minimal Image
FROM alpine:3.20

WORKDIR /app

# Install runtime certificates, timezone, and create non-root user
RUN apk --no-cache add ca-certificates tzdata && \
    addgroup -S appgroup && adduser -S -G appgroup appuser

# Copy compiled binary from builder
COPY --from=builder /app/api /app/api

USER appuser

ENV PORT=3000 \
    TZ=Asia/Bangkok

EXPOSE 3000

ENTRYPOINT ["/app/api"]
