BINARY := extrasdb-indexer
CMD := ./cmd/extrasdb-indexer

.PHONY: help build test test-race vet fmt check clean cross-build

help:
	@echo "Targets: build, test, test-race, vet, fmt, check, cross-build, clean"

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/$(BINARY) $(CMD)

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

check:
	@test -z "$$(gofmt -l .)" || (echo "Run 'make fmt' to format Go files:"; gofmt -l .; exit 1)
	go vet ./...
	go test -race ./...

cross-build:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-darwin-arm64 $(CMD)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-linux-amd64 $(CMD)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-linux-arm64 $(CMD)

clean:
	rm -rf bin dist reports coverage.out
