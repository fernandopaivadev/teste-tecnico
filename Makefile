.PHONY: run lint test build

run:
	go run cmd/app/main.go

test:
	go test ./...

build:
	go build -o bin/seatreservation cmd/app/main.go