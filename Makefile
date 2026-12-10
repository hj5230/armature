.PHONY: build vet test test-web hygiene clean

BINARY := bin/armature

build:
	go build -o $(BINARY) ./cmd/armature

vet:
	go vet ./...

test:
	go test -race ./...

test-web:
	node --test packages/*/test/*.test.mjs

hygiene:
	@! grep -rnE "(/[U]sers/[a-zA-Z0-9._-]+|BEGIN (RSA|EC|OPENSSH) PRIVATE KEY)" . --exclude-dir=.git --exclude-dir=bin --exclude-dir=node_modules
	@echo "hygiene check passed"

clean:
	rm -rf bin/
