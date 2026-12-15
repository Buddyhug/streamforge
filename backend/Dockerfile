# Stage 1: Build
FROM golang:1.23-alpine AS builder

WORKDIR /app
RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/bin/server ./cmd/server

# Stage 2: Runtime
FROM alpine:3.20

WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata && \
    mkdir -p /app/data/exports /app/data/logos

COPY --from=builder /app/bin/server /app/server

EXPOSE 8080
ENTRYPOINT ["/app/server"]
