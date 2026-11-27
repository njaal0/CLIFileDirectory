.PHONY: install uninstall build test

install:
	./install.sh

uninstall:
	filenav uninstall || "$$(go env GOPATH)/bin/filenav" uninstall

build:
	go build -o bin/filenav ./cmd/filenav

test:
	go test ./...
