.PHONY: run test test-integration lint docker-up docker-down tidy

run:
	go run ./cmd/server

test:
	go test ./...

test-integration:
	go test -tags=integration ./test/... -v

lint:
	go vet ./...
	gofmt -l .

docker-up:
	docker compose up --build

docker-down:
	docker compose down

tidy:
	go mod tidy
