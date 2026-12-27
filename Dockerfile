# Multi-stage build for all FlowSync Go binaries
FROM golang:1.26-alpine AS builder

WORKDIR /src
RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/event-publisher ./cmd/event-publisher \
 && CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/inventory-worker ./cmd/inventory-worker \
 && CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/email-worker ./cmd/email-worker \
 && CGO_ENABLED=0 GOOS=linux go install github.com/pressly/goose/v3/cmd/goose@latest \
 && cp "$(go env GOPATH)/bin/goose" /out/goose

FROM alpine:3.21

WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /out/api /usr/local/bin/api
COPY --from=builder /out/event-publisher /usr/local/bin/event-publisher
COPY --from=builder /out/inventory-worker /usr/local/bin/inventory-worker
COPY --from=builder /out/email-worker /usr/local/bin/email-worker
COPY --from=builder /out/goose /usr/local/bin/goose
COPY migrations /app/migrations

EXPOSE 8080
CMD ["api"]
