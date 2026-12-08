Feature: Tools check and next steps
  Attendees learn what their machine needs before the session starts, and every command says what to do next.

  Background:
    Given Ada is joined to open session "BRNO-7K2Q" with 3 tasks
    And the session's tasks require "go>=1.27" and "node>=24"

  Scenario: Doctor checks the tools the session needs
    Given Ada's machine has go "1.27.1" and node "20.11.0"
    When Ada runs "agentmark doctor"
    Then it exits non-zero and lists "ok        git", "ok        go 1.27.1" and "too old   node 20.11.0 (needs 24 or newer)"
    And it explains how to install Node.js 24 on her system
    And it lists the transcript folders it found and mentions "--transcripts <dir>"

  Scenario: Doctor before joining checks the usual tools
    Given Bob has not joined and his machine has go "1.25.0"
    When Bob runs "agentmark doctor"
    Then it says "Not joined yet" and lists git, go, node and corepack
    And it exits non-zero

  Scenario: Join says what comes next
    When Bob joins the session
    Then the CLI tells him to run "agentmark doctor" now and "agentmark start" when the organizer says go

  Scenario: Start warns about missing tools and carries on
    Given Ada's machine has go "1.27.1" and node "20.11.0"
    When Ada runs "agentmark start" in "~/work"
    Then it warns "some tools this session needs are missing or too old" with the fix and still creates the task dirs

  Scenario: Start says what to do now and saves it in START_HERE.md
    When Ada runs "agentmark start" in "~/work"
    Then it prints "What to do now" with "cd" and the absolute session folder, each task folder and "agentmark submit"
    And "START_HERE.md" in the session folder holds the same guide and is in no task's diff
    And running "agentmark start" again succeeds and keeps "START_HERE.md"

  Scenario: Status ends with the next action
    Given Ada ran "agentmark start" in "~/work"
    When Ada runs "agentmark status" in her session folder
    Then the last line starts with "Next: open" and names "1-login-rate-limit"

  Scenario: Status from another folder names the folder start used
    Given Ada ran "agentmark start" in "~/work"
    When Ada runs "agentmark status" from a different folder
    Then the last line names her first task folder by its full path

  Scenario: Start before the session opens says to wait
    Given the session is "draft"
    When Ada runs "agentmark start"
    Then the CLI says to wait for the organizer to say go, then run "agentmark start" again

  Scenario: A running report says what to do now
    Given Ada ran "agentmark start" in "~/work"
    When anyone opens Ada's report
    Then the page has a "What to do now" panel with how to work and hand in
    And her report's progress lists her 3 task folders as not submitted, with the deadline
    And once the session closes the progress is inactive, so the panel stays hidden
