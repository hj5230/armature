.PHONY: build vet test clean

BINARY := bin/armature

build:
	go build -o $(BINARY) ./cmd/armature

vet:
	go vet ./...

test:
	go test -race ./...

clean:
	rm -rf bin/
