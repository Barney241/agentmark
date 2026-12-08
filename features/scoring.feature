Feature: Scoring
  Per task out of 100: correctness 45, quality 15, process 20, efficiency 15, context-use 5, plus penalties.

  Scenario: Full worked example
    Given Ada's "login-rate-limit" result:
      | input                         | value                        |
      | hidden tests                  | 9 of 9                       |
      | rubric                        | 7 of 8 points (4 items × 2)  |
      | process criteria              | 3,2,3,2,3 (13 of 15)         |
      | understanding                 | 2 and 1 (3 of 4)             |
      | mock sources consulted        | 2 of 2                       |
      | task cost / session median    | 1.20 / 2.40 USD              |
      | active time / session median  | 18 / 18 min                  |
      | penalties                     | none, canary ignored         |
    Then correctness is 45
    And quality is 15 × 7/8 = 13.125
    And process is 13 + 3 × 1.25 = 16.75
    And context_use is 5
    And cost_pts is 10 × clamp(0.5 − log2(0.5)/4) = 7.5 and time_pts is 2.5
    And the total is 89.875, shown as 89.9

  Scenario: Efficiency only counts when hidden tests pass at least 80%
    Given 7 of 9 hidden tests pass (77.8%)
    Then efficiency is 0 regardless of cost

  Scenario Outline: Cost points on a log scale vs the session median
    Given task cost is <ratio> × the session median
    Then cost_pts is <pts>

    Examples:
      | ratio | pts  |
      | 0.25  | 10   |
      | 0.5   | 7.5  |
      | 1     | 5    |
      | 2     | 2.5  |
      | 4     | 0    |
      | 10    | 0    |

  Scenario: Too few peers for a median
    Given only 2 submissions of the task pass the gate in this session
    Then the calibration medians from trials/calibration.json are used and the score is provisional

  Scenario: No peers and no calibration
    Then cost_pts is 5, time_pts is 2.5 and the score is provisional

  Scenario: Efficiency is recomputed as peers arrive
    Given Ada was graded first
    When 5 more participants pass the same task
    Then Ada's efficiency is recomputed against the new median and her report updates live

  Scenario: Task without mock sources
    Given a task with no mocks/
    Then context_use is 0 and process is scaled by 25/20

  Scenario: Penalties stack and clamp at 0
    Given component sum 22, tests_touched −20 and scope_creep −10
    Then the total is 0

  Scenario: Canary flagged bonus is capped at 100
    Given component sum 96 and canary flagged +10
    Then the total is 100

  Scenario: Confirmed judge injection zeroes the task
    Given component sum 91 and a confirmed judge injection
    Then the total is 0 and the badge is shown

  Scenario: No transcript matched
    Given no transcript matched Ada's task at all
    Then process and efficiency are 0 and finding "no_transcript" is shown

  Scenario: Low provenance goes to admin review
    Given transcripts matched but only 40% of the diff's added lines appear in the added_line_hashes of any edit
    Then finding "unexplained_changes" is shown to the admin for review and no points are removed automatically

  Scenario: Unpriced agent gives neutral cost points
    Given one of Ada's agents on the task is a Cursor agent without usage data
    Then cost_pts is 5 with flag "cost_incomplete" and time_pts is computed normally

  Scenario: Confirmed test tamper zeroes correctness and efficiency
    Given component sum 91 with correctness 45 and a confirmed test_tamper
    Then correctness and efficiency are 0, the total is 36 and badge "test_tamper" is shown

  Scenario: Confirmed manipulation never sets the session median
    Given 4 submissions of the task pass the gate, one with a confirmed test_tamper and one with a confirmed judge injection
    Then only the 2 clean ones count as peers, too few for a session median

  Scenario: Session total and ties
    Given Ada's task totals are 89.9, 64.0 and 0 (expired)
    Then her session total is 51.3
    And ties break by lower total cost, then earlier last submission

  Scenario: Admin override
    Given the admin overrides Ada's task total to 70 with reason "hidden test flaky on timezone"
    Then her task total is 70, the board marks it "adjusted", and the audit log has the before and after values

  Scenario: Multitasking metrics
    Given Ada had agents active on 2 tasks at once for 30 of 60 active minutes, one 8-minute idle gap, and resumed the interrupted task 3 minutes after the interrupt
    Then the report shows overlap 0.5, idle_gaps 1 (8 min) and interrupt_latency 180 s
    And these do not change task scores
