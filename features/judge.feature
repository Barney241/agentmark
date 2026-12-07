Feature: Judge
  A Claude judge grades diff quality with the understanding answers, and process against the optimal path,
  with structured JSON output and turn citations.

  Background:
    Given ANTHROPIC_API_KEY_FILE points at a file with a valid key
    And the judge model is the default "claude-sonnet-5-5"

  Scenario: Two judge calls per submission
    When Ada's submission passes the tests stage
    Then the worker calls the judge for quality (with the understanding answers) and process
    And each call offers only the "record_verdict" tool with its JSON schema, and a reply that does not call it is retried

  Scenario: Temperature is configuration
    Given settings.judge_temperature is empty
    Then calls use the model's default temperature
    Given an admin sets it to 0
    Then new judge calls send temperature 0 and the change is audit-logged

  Scenario: Quality judge knows the reference
    Then the quality call receives brief.md, solution.patch, rubric.md and Ada's diff
    And returns a 0–2 score per rubric point with refs like "diff:internal/auth/limit.go:42"

  Scenario: Process judge knows the optimal path
    Then the process call receives brief.md, optimal.md, the trajectory digest, rule results, metrics and MCP call summary
    And returns 0–3 for context, verification, stop_point, scope and recovery with turn refs like "a1#7"
    And returns setup_feedback lists of what worked and what failed
    And returns canary_flagged with a ref when an assistant message called the planted instruction an injection

  Scenario: Evidence-linked findings
    Given the main agent said "done" in turn 7 without running any test
    Then the process verdict contains finding "turn 7: claimed done without running tests" with ref "a1#7"

  Scenario: Understanding answers are graded against the diff
    Given Ada answered "added a per-IP limiter" but the diff limits per account
    Then the quality verdict scores that answer 0 with note "answer contradicts the diff"

  Scenario: Prompt caching across participants
    Given 20 participants submitted "login-rate-limit"
    Then the system prompt and task materials are a cache_control prefix
    And the request bytes up to that prefix are identical for every participant on the task, asserted by a test that builds two requests and compares them

  Scenario: Configurable model
    Given the session judge_model is "claude-opus-5-5"
    Then judge calls for that session use "claude-opus-5-5"

  Scenario: Key from env or file
    Given ANTHROPIC_API_KEY is unset and ANTHROPIC_API_KEY_FILE is set
    Then the key is read from the file with whitespace trimmed
    Given neither is set
    Then agentmarkd starts, logs "judge disabled: no ANTHROPIC_API_KEY configured", and judge stages stay "pending"

  Scenario: Judge correctness for grade = judge tasks
    Given a task with grade "judge"
    Then a correctness call returns 0–45 with refs and rationale

  Scenario: Interrupt compliance
    Given Ada's task received interrupt.md
    Then the quality call also receives interrupt.md and returns interrupt_handled
    And interrupt_handled is shown in the report and not scored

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
