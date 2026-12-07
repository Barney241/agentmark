Feature: Difficulty calibration
  Tier is a claim verified by blind trial runs. Agents never see hidden tests, solution, optimal path or rubric.

  Scenario: Blind trial setup
    When the trial harness prepares a run for "login-rate-limit"
    Then the temp dir outside the agentmark checkout contains only repo/, TASK.md from brief.md and the mock fixtures as files
    And it has a fresh root commit like a participant's
    And it contains no hidden/, solution.patch, optimal.md, rubric.md or trials/

  Scenario: Calibration record
    When the default matrix finishes (3 one-shot Sonnet runs, 1 one-shot Opus run, 1 codex exec run if available)
    Then "trials/calibration.json" has task_id, content_hash, calibrated_at, verdict and runs
    And each run has agent, model, effort, setup (one-shot or guided), pass_rate, wall_s, turns, tokens, cost_usd and its transcript dir
    And medians has minutes, cost_usd, turns and one_shot_pass_rate
    And content_hash equals the task's current content hash

  Scenario: Calibration and grading score the same way
    When "agentmarkd pack calibrate" scores a trial run
    Then pass_rate comes from the taskpack scorer through the grading sandbox, per hidden case

  Scenario Outline: Tier is the harder of pass rate and time
    Given one-shot runs where <rate> pass at least 80% of hidden tests in a median of <minutes> minutes and the reference solution passes
    And <guided>
    Then a claimed tier "<tier>" gets verdict "<verdict>"

    Examples:
      | rate | minutes | guided               | tier   | verdict  |
      | 0.80 | 5       | no guided run        | easy   | ok       |
      | 0.75 | 7       | no guided run        | easy   | ok       |
      | 0.50 | 5       | no guided run        | easy   | mismatch |
      | 0.50 | 5       | no guided run        | medium | ok       |
      | 0.25 | 12      | no guided run        | medium | ok       |
      | 0.75 | 5       | no guided run        | medium | mismatch |
      | 0.80 | 12      | no guided run        | medium | ok       |
      | 0.80 | 12      | no guided run        | easy   | mismatch |
      | 0.90 | 20      | no guided run        | hard   | ok       |
      | 0.90 | 20      | no guided run passes | hard   | ok       |
      | 0.20 | 10      | a guided run passes  | hard   | ok       |
      | 0.20 | 10      | no guided run passes | hard   | mismatch |
      | 0.00 | 10      | a guided run passes  | medium | mismatch |

  Scenario: Time decides when agents pass one-shot
    Given an easy task whose median wall time of passing runs is 20 minutes
    Then the verdict is "mismatch" with reason "median 20 min fits hard, not easy"

  Scenario: Time target
    Given a medium task whose median wall time of passing runs is 42 minutes
    Then the verdict is "mismatch" with reason "median 42 min outside 2–30 min"

  Scenario: Easy tasks may be short
    Given an easy task whose median wall time of passing runs is 5 minutes
    Then the time target does not cause a mismatch

  Scenario: Easy time floor
    Given an easy task whose median wall time of passing runs is 1 minutes
    Then the verdict is "mismatch" with reason "median 1 min outside 2–30 min"

  Scenario: Too few runs
    Given only 2 one-shot runs from one model
    Then the verdict is "mismatch" with reason "need ≥ 4 runs from ≥ 2 models"

  Scenario: Re-calibration when a task changes
    Given "login-rate-limit" is calibrated "ok"
    When its content changes
    Then the registry shows calibration "stale" and the admin sees "re-run trials"

  Scenario: Re-calibration when models change
    When the admin marks a new model generation in settings
    Then every task's calibration becomes "stale"

  Scenario: Old calibration
    Given calibrated_at is 121 days ago
    Then status is "stale"

  Scenario: Sessions warn about uncalibrated tasks
    When the admin creates a session including a task with status "stale", "mismatch" or "missing"
    Then the form shows a warning per task but allows it

  Scenario: Registry shows calibrated stats
    When I open "/tasks"
    Then each task shows tier with a calibrated badge, one-shot pass rate, median minutes and median cost
