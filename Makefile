BINARY := bin/feature-flag
CONFIG ?= conf/test.json
IMAGE ?= feature-flag

.PHONY: build test lint run docker

build:
	go build -o $(BINARY) ./cmd/feature-flag

test:
	go test -race -cover ./...

lint:
	go vet ./...
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "Run gofmt on:"; echo "$$files"; exit 1; fi

run: build
	./$(BINARY) --config_file=$(CONFIG)

docker:
	docker build -t $(IMAGE) .
