VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test vet fmt acceptance acceptance-docker check

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/agentmarkd ./cmd/agentmarkd
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/agentmark ./cmd/agentmark

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

acceptance:
	go test -count=1 -run TestFeatures -v ./test/acceptance

acceptance-docker:
	AGENTMARK_ACCEPTANCE_DOCKER=1 go test -count=1 -run TestFeatures -v ./test/acceptance

check: vet test build
	gofmt -l . | (! grep .)
