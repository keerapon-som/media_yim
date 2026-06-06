# Stage 1: Build the Go binary
FROM golang:1.26-alpine AS builder

WORKDIR /app

# Copy go.mod and go.sum and download dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and build
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o media_management_svc .

# Stage 2: Final minimal image
FROM alpine:3.18

WORKDIR /app

# Install ca-certificates for potential HTTPS external API calls
RUN apk --no-cache add ca-certificates

# Copy binary from builder
COPY --from=builder /app/media_management_svc .
COPY --from=builder /app/.env .

# Expose port
EXPOSE 8080

# Command to run
CMD ["./media_management_svc"]
