BINARY := bin/feature-flag
CONFIG ?= conf/test.json
IMAGE ?= feature-flag

.PHONY: build test lint run docker

build:
	go build -o $(BINARY) ./cmd

# -race also turns on pointer checks, which murmur3 v1.1.0 (the latest release)
# does not pass. Turn them off for that package only.
test:
	go test -race -cover -gcflags=github.com/spaolacci/murmur3=-d=checkptr=0 ./...

lint:
	go vet ./...
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "Run gofmt on:"; echo "$$files"; exit 1; fi

run: build
	./$(BINARY) --config_file=$(CONFIG)

docker:
	docker build -t $(IMAGE) .
