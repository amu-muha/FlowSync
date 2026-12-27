# FlowSync — Distributed Order Processing & Real-Time Notification Platform

FlowSync is an event-driven order-processing platform built with **Go**, **PostgreSQL**, **RabbitMQ**, **WebSockets**, and **React + TypeScript + Tailwind CSS**.

It demonstrates how independent backend services communicate reliably using the **Transactional Outbox Pattern**, **idempotent consumers**, **TTL-based exponential-backoff retry queues**, a **Dead Letter Queue (DLQ)**, and a **RabbitMQ fanout bridge** for horizontally scalable real-time WebSocket updates.

---

## Architecture

```text
React Frontend ──► Go API (Chi) ──► PostgreSQL (orders + outbox_events in 1 Tx)
   ▲                                      │
   │ WebSocket                            ▼
   │                              event-publisher (FOR UPDATE SKIP LOCKED)
   │                                      │
   │                                      ▼
   │                              RabbitMQ (orders.exchange)
   │                                 ├──► inventory.queue ──► inventory-worker
   │                                 ├──► email.queue     ──► email-worker
   │                                 ├──► retry.1s..16s   ──► (TTL -> orders.exchange)
   │                                 └──► orders.dlq      ──► dead_letter_events
   │
   └─────── notifications.fanout ◄── status updates
```

---

## Tech Stack

- **Backend:** Go (`chi/v5`, `pgx/v5`, `sqlc`, `goose`, `gorilla/websocket`, `golang-jwt/jwt/v5`, `amqp091-go`)
- **Frontend:** React 19, TypeScript, Vite, Tailwind CSS v4, React Router
- **Database & Broker:** PostgreSQL 16, RabbitMQ 3.13 Management
- **Infrastructure & CI:** Docker, Docker Compose, Nginx, GitHub Actions

---

## Quick Start (Full Stack with Docker Compose)

```bash
cp .env.example .env
docker compose --profile fullstack up --build
```

- **Frontend:** http://localhost:3000
- **Go API:** http://localhost:8080/api/v1/health
- **RabbitMQ Management UI:** http://localhost:15672 (`flowsync` / `flowsync`)

---

## Local Development

1. **Start PostgreSQL & RabbitMQ:**
   ```bash
   cp .env.example .env
   make up
   ```
2. **Apply Database Migrations:**
   ```bash
   make migrate-up
   ```
3. **Run Backend Services (in separate terminals):**
   ```bash
   go run ./cmd/api
   go run ./cmd/event-publisher
   go run ./cmd/inventory-worker
   go run ./cmd/email-worker
   ```
4. **Run Frontend:**
   ```bash
   cd frontend
   npm install
   npm run dev
   ```

---

## Running Tests

- **Unit & HTTP tests:**
  ```bash
  go test -v ./...
  ```
- **Integration tests** (requires running Postgres with migrations applied + RabbitMQ):
  ```bash
  INTEGRATION_TEST=true go test -v ./tests/...
  ```

---

## Reliability Guarantees

- **Transactional Outbox:** `POST /api/v1/orders` commits `orders`, `order_items`, and `outbox_events` atomically and returns `202 Accepted`. If RabbitMQ is down, unpublished events remain in `outbox_events` until `event-publisher` relays them.
- **Idempotent Consumers:** Workers insert into `events` with `UNIQUE (event_id, consumer_name)` inside their transaction so duplicate broker deliveries never repeat stock deductions or emails.
- **Deadlock-Free Inventory Deduction:** Items are sorted by `productId` before atomic `available_qty >= quantity` updates.
- **Exponential Backoff & DLQ:** Failed deliveries route through `retry.1s → retry.2s → retry.4s → retry.8s → retry.16s` TTL queues before landing in `orders.dlq` and `dead_letter_events` for admin replay.
- **Cross-Instance WebSockets:** Workers publish `order.status.updated` to `notifications.fanout`; every `api` instance consumes from an exclusive queue and pushes to its verified `userID` room.
