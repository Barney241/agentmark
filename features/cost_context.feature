Feature: Cost, context and brute-force signals
  Cost is API list-price equivalent over every agent that touched the task, so subscriptions and API keys compare fairly.

  Background:
    Given model_prices has "claude-sonnet-5-5" with input 3, cache_write_5m 3.75, cache_write_1h 6, cache_read 0.3, output 15 USD per 1M tokens, fast_multiplier 6, context_window 200000

  Scenario: Cost of one assistant event
    Given usage input 1000, cache_write_5m 20000, cache_read 50000, output 2000 on "claude-sonnet-5-5"
    Then the event cost is (1000×3 + 20000×3.75 + 50000×0.3 + 2000×15) / 1e6 = 0.123 USD

  Scenario: Fast mode is priced in
    Given the same usage with speed "fast"
    Then the event cost is 0.123 × 6 = 0.738 USD

  Scenario: Task cost sums every agent
    Given the task has a main Claude agent (1.20), two subagents (0.30, 0.25), a Codex agent from T3 Code (0.80) and a parallel attempt in a worktree (0.95)
    Then task cost is 3.50 USD

  Scenario: Subscription and API key users compare equally
    Given Ada used a subscription and Bob an API key with identical token usage
    Then their costs are equal

  Scenario: Glob price match
    Given no exact row for "claude-sonnet-5-5-20261201" and a row "claude-sonnet-5-*"
    Then the glob row prices it

  Scenario: Unknown model
    Given usage on model "mystery-1"
    Then it is priced with the "default" row and flagged "unpriced_model"
    When the admin adds a price for "mystery-1" and regrades metrics
    Then the cost is recomputed and the flag is cleared

  Scenario: Admin override survives a release
    Given the admin edited the output price of "claude-sonnet-5-5"
    When a new release migrates the vendored price snapshot
    Then the admin value is kept and seed rows update
    And agentmarkd never fetches prices at runtime

  Scenario: Codex cached input is not double counted
    Given a Codex response with input_tokens 21800 and cached_input_tokens 5888
    Then it is priced as 15912 input + 5888 cache_read

  Scenario: Judge cost is excluded
    Then the cost of agentmark's own judge calls never appears in participant cost

  Scenario: Peak context per agent
    Given an agent whose largest request had input 2 + cache_write 22440 + cache_read 150000
    Then peak_context is 172442 and peak_ratio is 0.86

  Scenario: Compactions and cache hit rate
    Given an agent with 2 compact_boundary events, cache_read total 900k and input + cache_write total 100k
    Then compactions is 2 and cache_hit is 0.90

  Scenario: Parallel attempts signal
    Given two non-subagent agents on one task with overlapping activity in different worktrees
    Then finding "parallel_attempts: 2" is recorded

  Scenario: Retry loop signal
    Given an agent ran "go test ./..." 4 times in a row and each returned an error with no edits between
    Then finding "retry_loop" cites the 4 turns

  Scenario: Tokens per changed line
    Given 2.4M total tokens and a 40-line diff while the session median for the task is 15k tokens per line
    Then tokens_per_line is 60000 and it is flagged

  Scenario: Max effort on a tiny diff
    Given a Codex agent with effort "xhigh" and a 12-line diff
    Then finding "max_effort_tiny_diff" is recorded

  Scenario: Cursor without usage
    Given a Cursor transcript with no token data
    Then its agent is "unpriced", excluded from cost, and the report says "cost unknown for 1 Cursor agent"
    And the task's cost_pts is the neutral 5 with flag "cost_incomplete", and peer medians are not rescaled

  Scenario: Report charts
    When Ada's task is graded
    Then her report shows a cost-over-time line, quality vs cost against session peers, and cost per passing hidden test
