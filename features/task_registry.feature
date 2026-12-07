Feature: Task registry
  Tasks live in tasks/<id>/ and are synced into the registry. Each task has one area tag and stack tags.

  Scenario: Sync loads a valid task
    Given "tasks/login-rate-limit/task.toml" with tier "medium", minutes 20, tags ["backend","go"], grade "tests"
    And the folder has brief.md, repo/, hidden/, solution.patch, optimal.md and rubric.md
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

  Scenario: Task with its own grading image
    Given "tasks/table-a11y/Dockerfile" exists
    When tasks are synced
    Then image "agentmark-task/table-a11y:<hash12>" is built and recorded as the task image

  Scenario: Task removed from disk
    Given task "old-task" is referenced by past runs
    When it is deleted from tasks/ and tasks are synced
    Then the registry row is kept with active false
    And new sessions cannot select it

  Scenario: Changed content marks calibration stale
    Given "login-rate-limit" has calibration status "ok"
    When its repo/ changes and tasks are synced
    Then its content hash changes and calibration status becomes "stale"

  Scenario: Public registry page
    When I open "/tasks"
    Then I see each active task with title, area, stack tags, tier, minutes and calibrated stats
    And I can filter by area and stack tag

  Scenario: OSS-based task keeps its license
    Given a task with source repo, commit and license "MIT"
    Then repo/LICENSE exists
    And the registry page shows the upstream repo and license

  Scenario: Secret files are never served
    When anyone requests a path under a task's hidden/, solution.patch, optimal.md, rubric.md or trials/ over HTTP
    Then the server returns 404
