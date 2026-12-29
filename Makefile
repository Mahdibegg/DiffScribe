.PHONY: test vet build man install clean

GO ?= go
PREFIX ?= $(HOME)/.local
VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)

test:
	$(GO) test -v ./...

vet:
	$(GO) vet ./...

build:
	$(GO) build -ldflags "-X main.version=$(VERSION)" -o gmd ./cmd/gmd
	$(GO) build -o gmd-bot ./cmd/gmd-bot

man:
	$(GO) run ./cmd/gmd gen-man

install:
	install -d $(PREFIX)/bin
	GOBIN=$(PREFIX)/bin $(GO) install ./cmd/gmd

clean:
	rm -f gmd gmd-bot
