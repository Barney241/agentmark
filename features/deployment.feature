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
    And the runtime image contains only agentmarkd, git, ca-certificates, tzdata and /tasks

  Scenario: Private task pack
    Given AGENTMARK_TASKS_DIR points at a mounted directory
    Then tasks load from there instead of the baked /tasks

  Scenario: Release
    When a tag "v0.3.0" is pushed
    Then goreleaser publishes agentmark for linux/darwin amd64+arm64 and windows amd64, agentmarkd for linux amd64+arm64, checksums, and the ghcr image
