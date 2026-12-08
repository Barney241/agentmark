Feature: Submission
  Exactly one final submission per task. The CLI diffs, discovers transcripts, redacts, previews, asks, uploads.

  Background:
    Given Ada started session "BRNO-7K2Q" and is inside "agentmark-BRNO-7K2Q/1-login-rate-limit"
    And she changed 3 files and Claude Code transcripts for this repo exist

  Scenario: Happy path
    When Ada runs "agentmark submit"
    Then the CLI computes the diff against the root commit, including uncommitted and untracked files, excluding TASK.md and .agentmark/
    And it asks the 2 understanding questions and reads her answers
    And it shows the preview: changed files with +/- counts, matched transcripts (provider, file, agents, turns, tokens, time range, match method), redaction counts by kind, upload size
    And it asks "Upload this? [y/N]"
    When she answers "y"
    Then the upload returns 201
    And the CLI prints "https://am.example.com/r/<slug>#login-rate-limit"
    And the feed shows "Ada L. submitted login-rate-limit"

  Scenario: Declining the upload sends nothing
    When Ada runs "agentmark submit" and answers "n"
    Then no request is made to the submissions endpoint
    And the task stays "started"

  Scenario: Inspect the exact payload
    When Ada runs "agentmark submit --show"
    Then the full redacted payload is written to ".agentmark/upload-preview.json" and opened in $PAGER before the prompt

  Scenario: Second submission is rejected by the server
    Given Ada already submitted "login-rate-limit"
    When she runs "agentmark submit" again
    Then the CLI says "already submitted" before computing anything
    And a crafted second upload for the same assignment gets 409 "already_submitted"
    And the submissions table has a unique index on assignment_task

  Scenario: Network retry is idempotent
    Given the upload succeeded but the response was lost
    When the CLI retries with the same idempotency key
    Then the server returns 200 with the same submission id and report URL

  Scenario: Concurrent submits from two devices
    When Ada's two linked devices submit "login-rate-limit" at the same moment
    Then exactly one gets 201 and the other gets 409 "already_submitted"

  Scenario: Submit from outside a task dir
    Given Ada is in "agentmark-BRNO-7K2Q"
    When she runs "agentmark submit"
    Then the CLI lists unsubmitted tasks and asks which one
    When she runs "agentmark submit slow-reports"
    Then that task is submitted

  Scenario: Submit from a worktree of the task repo
    Given Ada works in a git worktree created from the task repo
    When she runs "agentmark submit" there
    Then the CLI resolves the task by root commit and diffs that worktree

  Scenario: Empty diff
    Given Ada changed nothing
    When she runs "agentmark submit"
    Then the CLI warns "no changes; this scores 0 correctness" and requires typing "submit empty"

  Scenario: Deadline handling
    Given Ada's deadline is 15:15:00
    When her upload arrives at 15:16:30
    Then it is accepted (120 s grace)
    When an upload arrives at 15:17:01
    Then it gets 409 "deadline_passed" and the task stays "expired"

  Scenario: Understanding answers are required and bounded
    When Ada leaves an answer empty
    Then the CLI asks again
    When she types more than 600 characters
    Then the answer is cut at 600 with a notice

  Scenario: Oversized payload
    Given the redacted trajectory is larger than 20 MB gzip
    When Ada submits
    Then the CLI drops the largest tool results first, marks them truncated, and shows the reduced size in the preview
    And the server rejects anything above 25 MB with 413

  Scenario: Diff touching binary or huge files
    Given Ada added a 40 MB binary file
    When she submits
    Then the binary is listed in the preview as "binary, not uploaded" and recorded in diff_stats
    And the file counts toward scope rules

  Scenario: Submit with no transcripts found
    Given no transcript matches the task
    When Ada submits
    Then the preview warns "no transcripts found: process and efficiency will score 0"
    And she can pass "--transcripts <dir>" to add a location

  Scenario: Transcripts from another Claude Code profile
    Given her Claude Code transcripts live in "~/.claude-hub" instead of "~/.claude"
    When Ada runs "agentmark submit" and answers "n"
    Then the preview says it searched "~/.claude-hub" and lists the transcript matched by "root_commit"

  Scenario: Non-interactive submit
    When Ada runs "agentmark submit --yes"
    Then the preview is printed and the upload happens without a prompt
    And answers must be given via "--answer1" and "--answer2"
