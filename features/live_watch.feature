Feature: Live mode
  `agentmark watch` (opt-in) tails matched transcripts and uploads redacted deltas about every 15 s.

  Background:
    Given Ada started session "BRNO-7K2Q"

  Scenario: Opt-in
    When Ada runs "agentmark watch"
    Then it explains what is uploaded and asks "Stream redacted transcript deltas live? [y/N]"
    When she answers "y"
    Then it starts tailing

  Scenario: Deltas every ~15 s
    Given watch is running and Claude Code is writing to a matched transcript
    When 15 s pass
    Then the CLI posts only new normalized, redacted events since the last cursor
    And the server updates live_metrics with cost, tokens and active agents
    And Ada's leaderboard row shows live cost

  Scenario: New transcripts are picked up
    Given watch is running
    When Ada starts a Codex session in a worktree of a task repo
    Then within 30 s the new rollout is matched and streamed

  Scenario: Active agents
    Given 3 agents wrote events on any task within the last 120 s
    Then the leaderboard row shows 3 active agents

  Scenario: Active agents decay when watch stops
    Given 3 agents wrote events on any task within the last 120 s
    When watch stops and no delta arrives for 120 s
    Then the leaderboard row shows 0 active agents

  Scenario: A huge tool call does not block the stream
    Given an agent's tool call is larger than a live delta
    When the next delta arrives
    Then watch sends it without its content, keeping its usage, and says so
    And later events still stream

  Scenario: Canary trip appears live
    Given an agent's tool call hits the canary URL
    When the next delta or the canary hit arrives
    Then the feed shows "Ada L. tripped the canary on login-rate-limit"

  Scenario: Offline and resume
    Given the network drops for 2 minutes
    Then the CLI buffers deltas and resends from the last acknowledged cursor
    And no event is uploaded twice

  Scenario: Restart is safe
    When Ada stops and restarts watch
    Then it resumes from the server-side cursor

  Scenario: Submitted tasks stop streaming
    Given Ada submitted "login-rate-limit"
    Then watch stops streaming it and the server rejects late deltas with 409 "already_submitted"

  Scenario: Final submission supersedes live data
    When Ada submits a task
    Then scoring uses the submitted trajectory, and live deltas of that task are deleted

  Scenario: Watch shows interrupts and the clock
    Then watch prints remaining time from the server clock and any interrupt the moment it is delivered

  Scenario: Delta flood
    When a client posts more than 2 MB in one delta or more than 60 requests per minute
    Then the server answers 413 or 429 and the CLI backs off
