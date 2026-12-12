VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)
DOCKER_GID ?= $(shell stat -c %g /var/run/docker.sock 2>/dev/null || echo 999)

.PHONY: build test vet fmt acceptance acceptance-docker browser readme-shots seed pack-validate check up down prices e2e e2e-check e2e-record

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
	go test -count=1 -timeout 30m -run TestFeatures -v ./test/acceptance

acceptance-docker:
	AGENTMARK_ACCEPTANCE_DOCKER=1 go test -count=1 -timeout 30m -run TestFeatures -v ./test/acceptance

e2e:
	AGENTMARK_E2E=1 go test -count=1 -timeout 30m -run TestEndToEnd -v ./e2e

e2e-check:
	go run ./e2e/cmd/e2e check

e2e-record:
	go run ./e2e/cmd/e2e record -judge real -task $(or $(TASK),hello-api) -run $(or $(RUN),r1)

browser:
	go test -tags dev -count=1 ./internal/web/... ./test/browser

readme-shots:
	AGENTMARK_README_SHOTS=$(CURDIR)/docs/images go test -tags dev -count=1 -run TestReadmeScreenshots -v ./test/browser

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
