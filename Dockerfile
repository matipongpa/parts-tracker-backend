# Stage 1: Build
FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY ./cmd ./cmd
COPY ./internal ./internal
COPY ./migrations ./migrations

RUN CGO_ENABLED=0 go build -o part-tracker ./cmd/server

# Stage 2: Run
FROM alpine:latest

RUN apk add --no-cache ca-certificates \
 && adduser -D -u 10001 app

# /app (not /root, which is 0700) so the non-root user can exec the binary.
WORKDIR /app
COPY --from=builder /app/part-tracker .

USER 10001
EXPOSE 8086
CMD ["./part-tracker"]
