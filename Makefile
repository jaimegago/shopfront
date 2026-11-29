VERSION ?= dev
CMDS := api web shopper

.PHONY: build test vet fmt images

build:
	go build ./...

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

images:
	@for c in $(CMDS); do \
		docker build --build-arg CMD=$$c --build-arg VERSION=$(VERSION) -t ghcr.io/jaimegago/shopfront-$$c:$(VERSION) . || exit 1; \
	done
