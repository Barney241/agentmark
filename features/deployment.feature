Feature: Deployment
  One agentmarkd binary, one agentmark CLI, a multi-stage Dockerfile and docker compose.

  Scenario: Compose up
    Given "secrets/anthropic_api_key" and "secrets/admin_secret" exist and AGENTMARK_PUBLIC_URL is set
    When I run "docker compose up -d"
    Then agentmarkd listens on 8090, migrations have run, model prices are seeded and tasks are synced
    And GET "/api/am/version" returns the server version

  Scenario: Data survives restarts
    Given a session with submissions
    When I run "docker compose down" and "docker compose up -d"
    Then all data is still there from the pb_data volume

  Scenario: Docker socket access
    Then agentmarkd reaches the host Docker daemon through the mounted socket with the docker group added
    And the README states that this grants root-equivalent access and is a workshop-only setup

  Scenario: Missing docker socket
    Given the socket is not mounted
    Then agentmarkd starts, logs "grading disabled: no docker", and tests stages stay pending

  Scenario: Missing public URL
    Given AGENTMARK_PUBLIC_URL is unset
    Then agentmarkd refuses to start with "AGENTMARK_PUBLIC_URL is required"

  Scenario: Single binary
    Then agentmarkd embeds PocketBase, the API, worker, grader, judge, mock MCP, canary and the static web
    And the runtime image contains only agentmarkd, git, ca-certificates, tzdata and the example task at /examples/tasks
    And it never contains a task from the private pack

  Scenario: Image runs as non-root with a writable data volume
    When the image is built with "--build-arg VERSION=v0.3.0"
    Then "agentmarkd --version" prints "v0.3.0"
    And "/pb_data" exists owned by the agentmark user before VOLUME is declared, so a fresh named volume is writable

  Scenario: Behind a reverse proxy
    Given Caddy terminates TLS and AGENTMARK_TRUSTED_PROXY_HEADERS is "X-Forwarded-For"
    Then rate limits and audit IP hashes use the forwarded client IP

  Scenario: Private task pack mounted read-only
    Given "./agentmark-tasks" is a clone of the private repo github.com/Barney241/agentmark-tasks
    When I run "docker compose up -d"
    Then compose mounts it at "/tasks" read-only and AGENTMARK_TASKS_DIR "/tasks" loads its tasks

  Scenario: Compose without the private pack
    Given "./agentmark-tasks" does not exist
    When I run "docker compose up -d"
    Then agentmarkd starts with only the example task and logs "no task pack mounted; loading examples only"

  Scenario: Release
    When a tag "v0.3.0" is pushed
    Then goreleaser publishes agentmark for linux/darwin amd64+arm64 and windows amd64, agentmarkd for linux amd64+arm64, checksums, and the ghcr image
