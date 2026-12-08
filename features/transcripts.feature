Feature: Transcript discovery and normalization
  Transcripts are the only process data. A transcript belongs to a task when its cwd is a repo whose root commit
  equals the task's root commit and it falls in the session window; fallback is the TASK.md token.

  Background:
    Given Ada's task "login-rate-limit" has root commit "R1" and task token "amt_X"
    And her run started at 14:00

  Scenario: Claude Code main session in the task repo
    Given "~/.claude/projects/<slug>/S1.jsonl" with cwd = the task repo and timestamps 14:05–14:30
    When discovery runs
    Then S1 is matched with method "root_commit"

  Scenario: Claude Code subagents are included
    Given "~/.claude/projects/<slug>/S1/subagents/agent-a1.jsonl" with isSidechain true, agentId "a1", sessionId "S1"
    And S1 is matched
    When discovery runs
    Then agent a1 is included as a subagent of S1 with parent_link "native"

  Scenario: Codex rollout in a worktree of the task repo
    Given "~/.codex/sessions/2026/12/07/rollout-…jsonl" whose session_meta cwd is a git worktree of the task repo
    When discovery runs
    Then it is matched because "git rev-list --max-parents=0 --all" in that cwd contains R1

  Scenario: Clone of the task repo
    Given a transcript whose cwd is a "git clone" of the task repo
    Then it is matched by root commit

  Scenario: Codex subagent rollout
    Given a rollout whose session_meta source is {"subagent": …} referencing a matched parent thread
    And its cwd no longer exists
    When discovery runs
    Then it is matched with method "parent"

  Scenario: Deleted worktree falls back to the task token
    Given a transcript whose cwd was deleted
    And the transcript contains "amt_X" because the agent read TASK.md
    When discovery runs
    Then it is matched with method "token"

  Scenario: Same repo outside the session window
    Given a transcript in an unrelated repo at 13:00
    When discovery runs
    Then it is not matched

  Scenario: Transcript started before the window but continued into it
    Given a transcript from 13:55 to 14:20 in the task repo
    Then it is matched (window starts at started_at − 10 min and overlap counts)

  Scenario: Multi-provider harness (T3 Code / Orca)
    Given T3 Code spawned Claude Code in the task repo and Codex in a worktree of it
    When discovery runs
    Then both transcripts are matched
    And the Codex agent gets the Claude agent as parent with parent_link "time" when it started inside the Claude agent's active interval

  Scenario: One transcript working on several tasks
    Given a Claude session with cwd "agentmark-BRNO-7K2Q" that edited files in two task repos
    When discovery runs
    Then it is a multi-task transcript
    And events are attributed by line cwd, then by tool-call file paths
    And unattributed events' tokens are split evenly across the two tasks

  Scenario: Cursor best effort
    Given "~/.cursor/projects/<slug>/agent-transcripts/" files in the window containing "amt_X"
    When discovery runs
    Then they are matched by token and parsed as far as possible
    And agents without usage data are marked "unpriced"

  Scenario: Custom config locations
    Given CLAUDE_CONFIG_DIR is "/data/claude" and CODEX_HOME is "/data/codex"
    When discovery runs
    Then those roots are searched as well as "~/.claude", every "~/.claude-<profile>" with a projects folder, "~/.codex" and every "~/.codex-<profile>" with a sessions folder

  Scenario: Extra transcript dirs
    When Ada runs "agentmark submit --transcripts /mnt/vm/.claude"
    Then that dir is searched with the same rules

  Scenario: Corrupt lines are skipped
    Given a matched transcript with one truncated JSON line
    When it is normalized
    Then the bad line is skipped and counted in the preview as "1 unreadable line"

  Scenario: Usage normalization for Claude
    Given an assistant line with input_tokens 2, cache_creation ephemeral_5m 22440, cache_read 20496, output 182, speed "standard"
    When it is normalized
    Then usage is input 2, cache_write_5m 22440, cache_write_1h 0, cache_read 20496, output 182

  Scenario: Duplicate Claude lines of one API message
    Given three assistant lines sharing message.id "msg_1" with the same usage
    When normalized
    Then the usage is counted once

  Scenario: Usage normalization for Codex
    Given a token_usage_record with input_tokens 21800, cached_input_tokens 5888, output_tokens 182, reasoning_output_tokens 108
    When normalized
    Then usage is input 15912, cache_read 5888, output 182, reasoning 108

  Scenario: Compaction detection
    Given a Claude line of type "system" with subtype "compact_boundary"
    Then the trajectory contains a compaction event for that agent

  Scenario: Turn references
    Given the main agent's 7th user→assistant exchange claimed "done" without running tests
    Then events of that exchange carry turn 7 and are citable as "a1#7"

  Scenario: Added-line hashes are taken before truncation
    Given an agent wrote a 9 KB file with a Write tool call
    When the trajectory is normalized
    Then the tool_call input is truncated to 4 KB
    And added_line_hashes holds the hash of every non-blank line of the full 9 KB content, computed after redaction
