FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /tmp/auth .

FROM alpine:3.24 AS runner

WORKDIR /app
COPY --from=builder /tmp/auth ./auth
EXPOSE 50052
ENTRYPOINT ["/app/auth"]
