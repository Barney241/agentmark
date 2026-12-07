Feature: Sessions
  The admin configures a session; participants start it once and get the same tasks and clock everywhere.

  Background:
    Given the registry has active tasks:
      | task_id          | area      | tier   |
      | login-rate-limit | backend   | medium |
      | table-a11y       | frontend  | medium |
      | slow-reports     | fullstack | hard   |
      | csv-import       | backend   | easy   |
      | form-wizard      | frontend  | easy   |

  Scenario: Create a mixed session
    When the admin creates a session with n_tasks 3, time_box 75 min, seed "ws-2026-12", tier_mix easy 1 medium 1 hard 1
    Then the session gets a unique join code like "ABCD-1234"
    And its status is "draft"

  Scenario: Tier mix that the pool cannot satisfy
    When the admin creates a session with tag filter area ["frontend"] and tier_mix hard 1
    Then creation fails with "no frontend task with tier hard"

  Scenario: Same tasks for everyone by default
    Given an open session with n_tasks 3 and seed "ws-2026-12"
    When Ada and Bob start
    Then both get the same 3 tasks in the same order

  Scenario: Backend-only session
    Given a session with tag filter area ["backend"] and n_tasks 2
    When Ada starts
    Then all her tasks have area "backend"

  Scenario: Participant picks a track at join
    Given a session with track_choice true and tracks "fe" (frontend) and "be" (backend)
    When Ada runs "agentmark start" without a track
    Then she gets 409 "track_required" and the CLI asks "Pick a track: fe, be"
    When she picks "be"
    Then all her tasks are backend tasks
    And a later "agentmark start --track fe" keeps track "be"

  Scenario: Start is idempotent across re-runs and machines
    Given Ada started at 14:00:00 server time with a 75 min time box
    When she runs "agentmark start" again at 14:20 on another linked machine
    Then she gets the same tasks, root commits and deadline 15:15:00
    And the clock was not reset

  Scenario: Deadline is capped by session close
    Given the session closes_at is 15:00
    When Ada starts at 14:30 with a 75 min time box
    Then her deadline is 15:00

  Scenario: Local clock skew does not matter
    Given Ada's laptop clock is 7 minutes fast
    When she runs "agentmark status"
    Then the remaining time is computed from server_now and the deadline

  Scenario: Start before the session opens
    Given the session is "draft"
    When Ada runs "agentmark start"
    Then she gets 409 "not_open" and no clock starts

  Scenario: Unsubmitted tasks score 0 at the deadline
    Given Ada submitted 2 of 3 tasks
    When her deadline plus the 120 s upload grace passes
    Then the expire job marks the third task "expired" with score 0
    And the feed shows "Ada L. ran out of time on slow-reports"

  Scenario: Scheduled interrupt
    Given the session has interrupt task "login-rate-limit" after 30 min
    And the task has interrupt.md
    When 30 minutes pass since Ada started
    Then Ada's login-rate-limit assignment gets interrupt_at set
    And "agentmark status" shows the interrupt text
    And the mock tracker issue gets a new comment with the interrupt text
    And the feed shows an interrupt event

  Scenario: Manual interrupt for one participant
    When the admin sends the interrupt for "login-rate-limit" to Ada only
    Then only Ada's assignment is interrupted

  Scenario: Interrupt on a task without interrupt.md
    When the admin sends an interrupt for "csv-import"
    Then it fails with "task has no interrupt.md"

  Scenario: Interrupt after the task was submitted
    Given Ada already submitted "login-rate-limit"
    When the scheduled interrupt fires
    Then it is skipped for Ada and recorded as "skipped: already submitted"

  Scenario: Config is locked once a run exists
    Given Ada started
    When the admin changes n_tasks, seed, tier_mix, task pool, tag filter, track_choice or tracks
    Then the change is rejected with "locked_after_start"
    And time box and closes_at can still be extended

  Scenario: Session close freezes scores
    When the admin closes the session
    Then every running run's deadline becomes the close time
    And an upload within 120 s of the close is still accepted
    And after the grace all running runs end, unsubmitted tasks expire, efficiency medians are final and scores stop being provisional

  Scenario: Task setup runs before the clock starts
    Given task "login-rate-limit" has setup "touch .setup-done" with setup_minutes 5
    When Ada runs "agentmark start"
    Then the CLI prints "setting up… (≤ 5 min)" and runs the setup in the task dir
    And her clock starts when setup finishes, not later than 5 minutes after start
