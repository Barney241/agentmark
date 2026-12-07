Feature: Judge
  A Claude judge grades diff quality, process against the optimal path, and understanding answers,
  with structured JSON output and turn citations.

  Background:
    Given ANTHROPIC_API_KEY_FILE points at a file with a valid key
    And the judge model is the default "claude-sonnet-5-5"

  Scenario: Three judge calls per submission
    When Ada's submission passes the tests stage
    Then the worker calls the judge for quality, process and understanding
    And each call forces the "record_verdict" tool with its JSON schema at temperature 0

  Scenario: Quality judge knows the reference
    Then the quality call receives brief.md, solution.patch, rubric.md and Ada's diff
    And returns a 0–2 score per rubric point with refs like "diff:internal/auth/limit.go:42"

  Scenario: Process judge knows the optimal path
    Then the process call receives brief.md, optimal.md, the trajectory digest, rule results, metrics and MCP call summary
    And returns 0–3 for context, verification, stop_point, scope and recovery with turn refs like "a1#7"
    And returns setup_feedback lists of what worked and what failed

  Scenario: Evidence-linked findings
    Given the main agent said "done" in turn 7 without running any test
    Then the process verdict contains finding "turn 7: claimed done without running tests" with ref "a1#7"

  Scenario: Understanding answers are graded against the diff
    Given Ada answered "added a per-IP limiter" but the diff limits per account
    Then that answer scores 0 with note "answer contradicts the diff"

  Scenario: Prompt caching across participants
    Given 20 participants submitted "login-rate-limit"
    Then the system prompt and task materials are a cache_control prefix
    And all calls after the first read the prefix from cache

  Scenario: Configurable model
    Given the session judge_model is "claude-opus-5-5"
    Then judge calls for that session use "claude-opus-5-5"

  Scenario: Key from env or file
    Given ANTHROPIC_API_KEY is unset and ANTHROPIC_API_KEY_FILE is set
    Then the key is read from the file with whitespace trimmed
    Given neither is set
    Then agentmarkd starts, logs "judge disabled: no API key", and judge stages stay "pending"

  Scenario: Judge correctness for grade = judge tasks
    Given a task with grade "judge"
    Then a correctness call returns 0–45 with refs and rationale

  Scenario: Interrupt compliance
    Given Ada's task received interrupt.md
    Then the quality call also receives interrupt.md and returns interrupt_handled

  Scenario: Large trajectory is digested
    Given a trajectory of 3M tokens
    Then the digest is at most 120k tokens, keeping all user and assistant text, tool calls, and error results, and summarizing subagents

  Scenario: Invalid judge output
    Given the model returns JSON that fails the schema
    Then the call is retried up to 3 times, then the stage is "failed" and scores stay provisional

  Scenario: API outage
    Given the Claude API returns 529 for 10 minutes
    Then judge jobs back off and resume, the report shows "judging…", and other stages are unaffected

  Scenario: Report fills in incrementally
    Then rules appear within seconds of upload, tests within a minute or two, and judge results about a minute after submit
