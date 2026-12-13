# Cozen Harness Dockerfile
# Multi-stage build for smaller final image

# ============================================================================
# Build stage
# ============================================================================
FROM golang:1.21-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates make

# Copy go mod files
COPY go.mod go.sum ./

# Download dependencies
RUN go mod download

# Copy source code
COPY . .

# Build the application with optimized flags
# CGO_ENABLED=0 for static linking
# GOOS=linux for Linux compatibility
# -ldflags "-s -w" to strip symbols and disable DWARF
RUN CGO_ENABLED=0 GOOS=linux go build -a -ldflags "-s -w" -o cozen ./cmd/cozen

# ============================================================================
# Runtime stage
# ============================================================================
FROM alpine:3.18

WORKDIR /app

# Install runtime dependencies
RUN apk --no-cache add ca-certificates tzdata

# Create non-root user for security
RUN addgroup -g 1001 -S cozen && \
    adduser -u 1001 -S cozen -G cozen

# Copy binary from builder (preserve permissions)
COPY --from=builder --chown=cozen:cozen /app/cozen .

# Copy configuration files
COPY --chown=cozen:cozen config.yaml .

# Create directories for data and certificates
RUN mkdir -p certs plugins data && \
    chown cozen:cozen certs plugins data

# Copy plugins directory (if exists)
COPY --chown=cozen:cozen plugins/ ./plugins/ || true

# Copy Next.js console (static files)
# Uncomment when web console is built
# COPY --from=builder --chown=cozen:cozen /app/web/console/dist ./web-console

# Set environment variables
ENV COZEN_HOME=/app
ENV DATABASE_HOST=postgres
ENV DATABASE_PORT=5432
ENV DATABASE_NAME=cozen
ENV DATABASE_USER=cozen
ENV DATABASE_PASSWORD=cozen
ENV SERVER_HOST=0.0.0.0
ENV SERVER_PORT=8080
ENV PROXY_PORT=8081
ENV JWT_SECRET=cozen-default-secret-change-me
ENV LOG_LEVEL=info
ENV LOG_FORMAT=json

# Switch to non-root user for security
USER cozen

# Expose ports
EXPOSE 8080 8081

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/api/health || exit 1

# Run the application
CMD ["./cozen"]
