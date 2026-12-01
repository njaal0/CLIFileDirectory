.PHONY: install uninstall build test

install:
	./install.sh

uninstall:
	"$$(go env GOPATH)/bin/navcd" --uninstall

build:
	go build -o bin/navcd ./cmd/navcd

test:
	./test/check.sh
