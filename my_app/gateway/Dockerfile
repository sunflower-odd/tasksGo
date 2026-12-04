FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.work go.work.sum ./
COPY gateway/go.mod gateway/go.sum ./gateway/
COPY ledger/go.mod ledger/go.sum ./ledger/

WORKDIR /src/gateway
RUN go mod download

COPY gateway/ /src/gateway/
COPY ledger/ /src/ledger/
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /tmp/gateway .

FROM alpine:3.24 AS runner

WORKDIR /app
COPY --from=builder /tmp/gateway ./gateway
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
