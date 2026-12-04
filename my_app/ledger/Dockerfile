FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /tmp/ledger ./cmd/ledger

FROM alpine:3.24 AS runner

WORKDIR /app
COPY --from=builder /tmp/ledger ./ledger
COPY --from=builder /src/budgets.json ./budgets.json
ENTRYPOINT ["/app/ledger"]
