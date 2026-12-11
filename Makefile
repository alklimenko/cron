GO ?= go
GOLANGCI_LINT ?= golangci-lint

.PHONY: all build test race cover lint fmt vet tidy clean

all: fmt vet test

build:
	$(GO) build ./...

test:
	$(GO) test ./...

race:
	$(GO) test -race -count=1 ./...

cover:
	$(GO) test -race -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out

fmt:
	gofmt -w .

vet:
	$(GO) vet ./...

lint: vet
	$(GOLANGCI_LINT) run ./...

tidy:
	$(GO) mod tidy

clean:
	rm -f coverage.out
