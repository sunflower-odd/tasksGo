FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /tmp/gateway .

FROM alpine:3.24 AS runner

WORKDIR /app
COPY --from=builder /tmp/gateway ./gateway
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
