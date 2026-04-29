build:
	go build ./...

run:
	go run ./cmd/operator

test:
	go test ./...

lint:
	go vet ./...
