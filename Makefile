.PHONY: build test test-db cover vet run tidy docker

build:
	go build ./...

test:
	go test ./...

cover:
	go test -coverprofile=coverage.out ./...
	@go tool cover -func=coverage.out | tail -1

vet:
	go vet ./...

run:
	go run ./cmd/server

tidy:
	go mod tidy

docker:
	docker build -t meta-ads-manager:local .

# Tests de integración contra un Postgres efímero en Docker.
TEST_PG_PORT ?= 55432
TEST_PG_IMAGE ?= postgres:16-alpine
test-db:
	@docker rm -f meta-ads-test-pg >/dev/null 2>&1 || true
	docker run -d --name meta-ads-test-pg -e POSTGRES_PASSWORD=test -e POSTGRES_DB=registry -p $(TEST_PG_PORT):5432 $(TEST_PG_IMAGE) >/dev/null
	@until docker exec meta-ads-test-pg pg_isready -U postgres >/dev/null 2>&1; do sleep 1; done
	@sleep 1
	TEST_DATABASE_URL="postgres://postgres:test@localhost:$(TEST_PG_PORT)/registry?sslmode=disable" go test ./internal/adapters/postgres/... ; status=$$?; docker rm -f meta-ads-test-pg >/dev/null; exit $$status
