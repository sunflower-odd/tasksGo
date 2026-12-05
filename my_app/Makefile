BUILD_DIR ?= $(CURDIR)/bin
PROTO = ledger/v1/ledger.proto
AUTH_PROTO = auth/v1/auth.proto

.PHONY: build test migrate-up migrate-down compose-up compose-down logs proto

build:
	mkdir -p "$(BUILD_DIR)"
	go build -o "$(BUILD_DIR)/gateway" ./gateway
	go build -o "$(BUILD_DIR)/ledger" ./ledger/cmd/ledger-server
	go build -o "$(BUILD_DIR)/auth" ./auth

test:
	go test ./gateway/... ./ledger/... ./auth/...

migrate-up migrate-down:
	@set -e; \
	if [ -z "$$DATABASE_URL" ] && [ -f .env ]; then . ./.env; fi; \
	goose -dir ledger/migrations postgres "$${DATABASE_URL:?Set DATABASE_URL in .env or the environment}" $(patsubst migrate-%,%,$@)

compose-up:
	docker compose up -d --build --wait

compose-down:
	docker compose down

logs:
	docker compose logs -f gateway ledger auth db redis

proto:
	protoc -I ./proto --go_out=./ledger --go_opt=paths=source_relative \
	  --go-grpc_out=./ledger --go-grpc_opt=paths=source_relative ./proto/$(PROTO)
	protoc -I ./proto --go_out=./gateway --go_opt=paths=source_relative \
	  --go_opt='M$(PROTO)=gateway/ledger/v1;ledgerv1' \
	  --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative \
	  --go-grpc_opt='M$(PROTO)=gateway/ledger/v1;ledgerv1' ./proto/$(PROTO)
	protoc -I ./proto --go_out=./auth --go_opt=paths=source_relative \
	  --go-grpc_out=./auth --go-grpc_opt=paths=source_relative ./proto/$(AUTH_PROTO)
	protoc -I ./proto --go_out=./gateway --go_opt=paths=source_relative \
	  --go_opt='M$(AUTH_PROTO)=gateway/auth/v1;authv1' \
	  --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative \
	  --go-grpc_opt='M$(AUTH_PROTO)=gateway/auth/v1;authv1' ./proto/$(AUTH_PROTO)
