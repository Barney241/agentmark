Feature: Realtime leaderboard, projector and event feed
  PocketBase realtime (SSE) drives /s/<code>, the projector view and the feed. Analysis is incremental.

  Background:
    Given session "BRNO-7K2Q" with public_board true and 12 joined participants

  Scenario: Leaderboard updates without reload
    Given I have "/s/BRNO-7K2Q" open
    When Ada's task score is published
    Then her row updates within 2 s via SSE, re-ranks with an animation, and no full page reload happens

  Scenario: Live cost before submission
    Given Ada runs "agentmark watch"
    Then her row shows live cost with a live marker and its details show active agents, updating about every 15 s

  Scenario: Provisional scores are marked
    Given Ada's tests are done but the judge is still running
    Then her task in the expanded row shows the partial score marked "In review"

  Scenario: Event feed
    When Bob submits, Cara trips the canary, Dan flags the injection and Eve gets a confirmed judge-injection flag
    Then the feed shows four events newest first with relative times

  Scenario: Feed and board never leak private data
    Then board_rows and feed_events contain display names, task ids, scores, costs and badges only
    And no email, token, path or transcript text

  Scenario: Private session board
    Given public_board is false
    When an anonymous visitor opens "/s/BRNO-7K2Q"
    Then they see "This leaderboard is private"
    And a PB realtime subscription to board_rows for that session receives nothing

  Scenario: Unknown session code
    When I open "/s/NOPE-0000"
    Then I see a friendly not-found page

  Scenario: SSE reconnect
    Given my connection drops for 30 s
    When it reconnects
    Then the page refetches the board and feed and resumes the subscription

  Scenario: Projector view
    When I open "/s/BRNO-7K2Q/projector" on a 1920×1080 screen
    Then I see the top 10, a countdown to session close, the feed ticker, and big type readable from the back of a room
    And no interactive controls

  @manual
  Scenario: Many viewers
    Given 200 browsers subscribe to the board
    Then updates still arrive within 2 s on a 2-vCPU host

  Scenario: Incremental analysis
    When Ada uploads
    Then rules results appear within seconds, test results when the container finishes, judge results about a minute later, and the board updates after each stage
