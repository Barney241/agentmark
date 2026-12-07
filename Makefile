VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)
DOCKER_GID ?= $(shell stat -c %g /var/run/docker.sock 2>/dev/null || echo 999)

.PHONY: build test vet fmt acceptance acceptance-docker browser seed pack-validate check up down prices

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

browser:
	go test -tags dev -count=1 ./internal/web/... ./test/browser

seed:
	go run -tags dev ./cmd/agentmarkd dev seed

pack-validate:
	go run ./cmd/agentmarkd pack validate examples/tasks

check: vet test build

prices:
	go run ./internal/cost/genprices

up:
	DOCKER_GID=$(DOCKER_GID) docker compose up -d --wait

down:
	docker compose down
