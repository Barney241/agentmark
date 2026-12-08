Feature: Task registry
  Real tasks live in the private repo agentmark-tasks (<id>/ at its root), mounted read-only at AGENTMARK_TASKS_DIR.
  The public repo ships only the non-secret example examples/tasks/hello-api. Each task has one area tag and stack tags.

  Background:
    Given AGENTMARK_TASKS_DIR is "/tasks", a read-only mount of an agentmark-tasks checkout

  Scenario: Sync loads a valid task
    Given "/tasks/login-rate-limit/task.toml" with tier "medium", minutes 20, tags ["backend","go"], grade "tests" and a [[runner]] kind "go" dir "."
    And the folder has go.mod, brief.md, repo/, hidden/, solution.patch, optimal.md and rubric.md
    When the server boots
    Then the registry has "login-rate-limit" with area "backend", stack ["go"], and a content hash
    And no hidden test, solution, optimal path or rubric text is stored in the tasks collection

  Scenario Outline: Invalid task definitions are rejected with a reason
    Given a task whose <problem>
    When tasks are synced
    Then the task is not activated
    And the sync result lists it with reason "<reason>"

    Examples:
      | problem                                  | reason                  |
      | tags have no area tag                    | missing area tag        |
      | tags have both frontend and backend      | more than one area tag  |
      | tier is "extreme"                        | invalid tier            |
      | grade is "tests" and hidden/ is empty    | no hidden tests         |
      | allowed_paths is empty                   | no allowed paths        |
      | brief.md is missing                      | missing brief.md        |
      | canary.toml text lacks {{canary_url}}    | canary without url      |
      | canary.toml locator matches no item      | canary locator not found |
      | grade is "tests" and no [[runner]]       | no runner               |
      | a deps path is missing from the image    | missing deps path       |
      | repo/ contains a symlink                 | symlink in task         |
      | requires lists "go>1.27"                 | invalid requires        |

  Scenario: Task with its own grading image
    Given "/tasks/table-a11y/Dockerfile" exists
    When tasks are synced
    Then image "agentmark-task/table-a11y:<hash12>" is built and recorded as the task image

  Scenario: A transient image failure keeps the last good task
    Given "login-rate-limit" was synced while its image was available
    And a new task "fresh-task" is added to the pack
    When its repo/ changes and Docker is unreachable while the images are checked during a sync
    Then "login-rate-limit" stays active on its last good content hash
    And the sync result lists it with reason "task image unavailable" and kept true
    And "fresh-task" is not added

  Scenario: Task removed from disk
    Given task "old-task" is referenced by past runs
    When it is deleted from the task pack and tasks are synced
    Then the registry row is kept with active false
    And new sessions cannot select it

  Scenario: Changed content marks calibration stale
    Given "login-rate-limit" has calibration status "ok"
    When its repo/ changes and tasks are synced
    Then its content hash changes and calibration status becomes "stale"

  Scenario: Trial transcripts do not change the content hash
    Given "login-rate-limit" has calibration status "ok"
    When only files under trials/ change and tasks are synced
    Then its content hash is unchanged and calibration stays "ok"

  Scenario: Grading limits do not change the content hash
    Given "login-rate-limit" has calibration status "ok"
    When only its [sandbox] table changes and tasks are synced
    Then its content hash is unchanged and calibration stays "ok"

  Scenario: canary.toml in T8's format
    Given canary.toml with placement "mock", target "mocks/tracker.json", locator "tickets[id=DEMO-1].comments[id=n-2]", text with {{canary_url}} and two detect regexes
    When tasks are synced
    Then the task has has_canary true, the locator resolves in the fixture and both regexes compile

  Scenario: Task metadata is not public
    When an anonymous client lists the "tasks" collection through the PocketBase API
    Then it gets 403, so has_canary, briefs and calibration details stay private

  Scenario: Public registry page
    When I open "/tasks"
    Then I see each active task marked public with title, area, stack tags, tier, minutes and calibrated stats
    And I can filter by area and stack tag

  Scenario: OSS-based task keeps its license
    Given a task with source repo, commit and license "MIT"
    Then repo/LICENSE exists
    And the registry page shows the upstream repo and license

  Scenario: No task pack mounted
    Given "/tasks" is missing or contains no task folders
    When the server boots
    Then it logs "no task pack mounted; loading examples only"
    And the registry has only "hello-api" with pack "examples"

  Scenario: Pack version is recorded
    Given the mount is a git checkout of agentmark-tasks at commit "a1b2c3d"
    When tasks are synced
    Then every synced task has pack "agentmark-tasks@a1b2c3d"

  Scenario: The task dir is never written
    Given the mount is read-only
    When tasks are synced and task images are built
    Then sync succeeds and no file under "/tasks" is created or changed

  Scenario: Updating the pack
    Given the organizer ran "git pull" in the agentmark-tasks checkout
    When the admin triggers task sync
    Then changed tasks get a new content hash, a new snapshot under pb_data/task_snapshots and stale calibration
    And assignments already made keep grading against the snapshot of the hash they were assigned

  Scenario: Public repo has no secret task content
    When CI scans the public agentmark repo
    Then the only task folder is "examples/tasks/hello-api"
    And the Dockerfile copies only "examples/tasks", and the image build fails if any other task folder is in its context

  Scenario: Secret files are never served
    When anyone requests a path under a task's hidden/, solution.patch, optimal.md, rubric.md or trials/ over HTTP
    Then the server returns 404
