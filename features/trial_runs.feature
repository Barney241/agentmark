Feature: Trial runs and end-to-end testing
  Real headless agent runs produce real transcripts; e2e uses them, with recorded fixtures for CI.

  Scenario: Drive a Claude Code trial with an isolated config
    Given a prepared blind trial dir for "login-rate-limit"
    When the harness runs "claude -p <TASK.md text>" with that dir as cwd and CLAUDE_CONFIG_DIR set to a temp dir holding only copied credentials
    Then no user CLAUDE.md, settings, plugins, hooks or MCP servers are loaded
    And the native transcript lands in "<temp>/projects/<slug>/" and is matched by root commit
    And the harness records wall time, the diff and the per-case pass rate

  Scenario: Drive a Codex trial
    When the harness runs "codex exec <TASK.md text>" in the trial dir with CODEX_HOME set to a temp dir holding only copied credentials
    Then the rollout in "<temp>/sessions/…" is matched and parsed

  Scenario: Cost cap
    Given a cap of 15 USD for a calibration batch
    When the running total of trial cost reaches the cap
    Then remaining runs are skipped and reported as skipped

  Scenario: Recording a fixture
    When a trial is saved as a fixture
    Then transcripts are redacted, the task dir and task token are replaced by "{{TASK_DIR}}" and "{{TASK_TOKEN}}", timestamps become offsets from run start, and they are stored with the diff and answers under "e2e/fixtures/<task>/<run>/" in the repo that owns the task (public for hello-api, agentmark-tasks for real tasks)
    And a SHA-256 manifest is written so CI detects edits

  Scenario: Fixtures are bound to the live run
    Given a recorded fixture participant
    When the e2e harness has run "agentmark start"
    Then it substitutes the real task dir, the new task token and run.started_at plus each offset into the fixture transcripts
    And places them under a temp CLAUDE_CONFIG_DIR or CODEX_HOME, so discovery matches them by root commit within the run window

  Scenario: Public CI e2e on the example task
    Given recorded fixtures for "examples/tasks/hello-api" and recorded judge responses
    When the public repo's CI runs the e2e suite without network
    Then a fixture participant joins, starts, submits via the CLI against a real agentmarkd, and the sandbox grades it
    And the stubbed judge replays recorded responses
    And the report and leaderboard show the expected score within ±0.1

  Scenario: Private pack e2e
    Given recorded fixtures for 3 real tasks stored in agentmark-tasks
    When agentmark-tasks CI checks out agentmark at a pinned ref and mounts itself as AGENTMARK_TASKS_DIR
    Then the same e2e runs over all 3 tasks
    And no private fixture or task file is ever committed to the public repo

  Scenario: Live e2e with real agents
    Given ANTHROPIC_API_KEY is available in a manual workflow
    When the live e2e runs
    Then fresh trials solve the tasks, the real judge grades, and the run reports scores and cost

  Scenario: Parser regression from fixtures
    When the transcript parsers change
    Then every fixture still normalizes to its golden trajectory, or the golden file is updated in the same PR
