VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test vet check pty install

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/sheaf ./cmd/sheaf

install:
	go install -ldflags "-X main.version=$(VERSION)" ./cmd/sheaf

test:
	go test ./...

vet:
	go vet ./...

# Real-pty end to end check; regenerates docs/screenshots.
# Needs: pip install pyte pillow
pty: build
	python3 scripts/ptycheck.py

check: vet test
