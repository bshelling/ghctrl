.PHONY: build test race lint fmt install rex-install clean

VERSION ?= $(shell git describe --always --dirty 2>/dev/null || echo "dev")
PREFIX ?= $(HOME)/.local

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/ghctrl ./cmd/ghctrl

test:
	go test ./...

race:
	go test -race ./...

lint:
	go vet ./...
	@if command -v staticcheck >/dev/null 2>&1; then \
		staticcheck ./...; \
	fi

fmt:
	gofmt -w .

install: build
	mkdir -p $(PREFIX)/bin
	@# Unlink first: overwriting a running binary in place makes macOS
	@# SIGKILL the new copy (stale code-signature cache on the same inode).
	rm -f $(PREFIX)/bin/ghctrl
	cp bin/ghctrl $(PREFIX)/bin/ghctrl

rex-install: build
	mkdir -p ~/.config/ghctrl
	./bin/ghctrl lua > ~/.config/ghctrl/ghctrl.lua

clean:
	rm -rf bin/ *.test
