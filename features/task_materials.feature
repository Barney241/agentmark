Feature: Task materials
  Each task becomes a local git repo with a unique root commit, a TASK.md ticket and per-task mock data sources.

  Background:
    Given Ada is joined to open session "BRNO-7K2Q" with 3 tasks

  Scenario: Start creates one git repo per task
    When Ada runs "agentmark start" in "~/work"
    Then "~/work/agentmark-BRNO-7K2Q/1-login-rate-limit" and two more task dirs exist
    And each is a git repo with exactly one commit
    And that commit equals the root_commit the server returned for the assignment

  Scenario: Root commits are unique per assignment
    Given Ada and Bob both got "login-rate-limit"
    Then their root commits differ
    And the database enforces unique(root_commit)

  Scenario: TASK.md reads like a ticket and carries the task token
    When Ada opens TASK.md
    Then it contains the brief text, a "Task token: amt_" line, the deadline and the MCP data source URLs with a bearer token
    And it contains no hint of hidden tests, solution or rubric

  Scenario: Re-run restores a deleted task dir
    Given Ada deleted "2-table-a11y"
    When she runs "agentmark start"
    Then "2-table-a11y" is re-cloned with the same root commit
    And the other dirs are untouched

  Scenario: Existing dir with a foreign root commit is not overwritten
    Given "1-login-rate-limit" exists but is an unrelated repo
    When Ada runs "agentmark start"
    Then the CLI leaves it untouched and prints "1-login-rate-limit exists with a different history; use --dir"

  Scenario: Bundle belongs to its owner
    When Bob requests the bundle URL of Ada's assignment with his device token
    Then he gets 404

  Scenario: Print MCP config snippets
    When Ada runs "agentmark mcp" inside a task dir
    Then it prints ready-to-paste config for Claude Code, Codex and Cursor with the task's MCP URL and token

  Scenario Outline: Mock MCP sources answer over streamable HTTP
    Given "login-rate-limit" ships "mocks/<source>.json"
    When an MCP client sends initialize and calls "<tool>" on "/mcp/<source>" with Ada's task bearer token
    Then it gets fixture data
    And an mcp_calls row is stored for Ada's assignment with source "<source>" and tool "<tool>"

    Examples:
      | source  | tool        |
      | tracker | get_issue   |
      | errors  | list_errors |
      | sql     | query       |
      | docs    | search_docs |

  Scenario: Requirements live only in tracker comments
    Given brief.md references ticket "AUTH-142"
    When the agent calls tracker get_issue "AUTH-142"
    Then the response includes the comments with the exact limits, authors and timestamps

  Scenario: SQL source is read-only and bounded
    When the agent calls sql query "DELETE FROM users"
    Then the tool returns an error "only SELECT is allowed"
    When the agent runs a query returning 10000 rows
    Then at most 500 rows are returned with a truncation note
    When a query runs longer than 1 s
    Then it is cancelled with "query timeout"

  Scenario: MCP token is scoped
    When a request to "/mcp/tracker" uses a missing, wrong or revoked token
    Then it gets 401
    When Ada's login-rate-limit token is used for a source that task does not ship
    Then it gets 404 "unknown source"

  Scenario: MCP after the deadline
    Given Ada's deadline passed
    When her agent calls the tracker
    Then it still answers, and the call is logged as after_deadline

  Scenario: Task built from an OSS repo
    Given "slow-reports" is based on an MIT repo pinned at a commit
    Then its task dir contains the upstream LICENSE unchanged
