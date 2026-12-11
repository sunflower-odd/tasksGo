FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /tmp/ledger ./cmd/ledger-server

FROM alpine:3.24 AS runner

WORKDIR /app
COPY --from=builder /tmp/ledger ./ledger
EXPOSE 50051 9091

ENTRYPOINT ["/app/ledger"]
