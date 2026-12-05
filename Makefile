.PHONY: build vet test test-web clean

BINARY := bin/armature

build:
	go build -o $(BINARY) ./cmd/armature

vet:
	go vet ./...

test:
	go test -race ./...

test-web:
	node --test packages/*/test/*.test.mjs

clean:
	rm -rf bin/
