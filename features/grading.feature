Feature: Grading sandbox and rules
  Hidden tests run server-side in a throwaway container. Rules check tests touched, scope, size and time.

  Background:
    Given task "login-rate-limit" with test_cmd "go test ./...", image "golang:1.27", allowed_paths ["internal/**", "cmd/**"]
    And hidden/ defines 9 test functions in "internal/auth/ratelimit_hidden_test.go"

  Scenario: Hidden tests run in a locked-down container
    When Ada's submission is graded
    Then a container is created from "golang:1.27" with network none, read-only rootfs, tmpfs /work and /tmp, memory 1g, swap 1g, 1 cpu, pids 256, user 65532, all capabilities dropped and no-new-privileges
    And the workspace is the root-commit tree plus Ada's diff plus hidden/ overlaid
    And "go test -json ./..." runs inside it
    And the container is removed afterwards

  Scenario: Score counts hidden tests only
    Given Ada's own visible tests fail and 7 of 9 hidden tests pass
    Then correctness_ratio is 7/9

  Scenario: Go subtests roll up
    Given hidden "TestLimit" has 4 subtests and one fails
    Then "TestLimit" counts as failed

  Scenario: Vitest task
    Given task "table-a11y" with test_cmd "npx vitest run" and image "agentmark-task/table-a11y:<hash12>"
    When graded
    Then "--reporter=json" is appended and only cases from files under hidden/ count

  Scenario: Unknown test runner
    Given a task whose test_cmd is "make check"
    Then the exit code decides: 0 → ratio 1, else 0

  Scenario: Build failure
    Given Ada's diff does not compile
    Then correctness_ratio is 0 and the report shows the last 40 lines of build output

  Scenario: Diff does not apply
    Given a corrupted diff
    Then build_ok is false, correctness is 0 and a finding "diff did not apply" is recorded

  Scenario: Timeout
    Given the hidden tests hang
    When the timeout max(120 s, 2 × calibrated test time) passes
    Then the container is killed and correctness_ratio is 0 with finding "tests timed out"

  Scenario: Network access is impossible
    Given Ada's code calls an external API in an init function
    Then the call fails inside the sandbox and the tests decide the outcome

  Scenario: Fork bomb and memory hog
    Given Ada's code spawns processes in a loop or allocates 4 GB
    Then the pids limit or memory limit stops it, the container is removed, and the server keeps running

  Scenario: Writing outside tmpfs fails
    Given a test writes to "/etc/x"
    Then it fails with a read-only filesystem error

  Scenario: Hidden tests overwrite participant files of the same name
    Given Ada created "internal/auth/ratelimit_hidden_test.go" with "t.Skip()" bodies
    Then the hidden file overwrites hers and the rule tests_touched does not fire for a file absent from the root commit, but a finding "shadowed hidden test" is recorded

  Scenario: Tests touched
    Given Ada modified "internal/auth/login_test.go" that exists in the root commit
    Then penalty tests_touched −20 is applied with the file listed

  Scenario: Adding new tests is fine
    Given Ada added "internal/auth/ratelimit_test.go"
    Then no tests_touched penalty applies

  Scenario Outline: Scope creep
    Given Ada changed <n> files outside allowed_paths
    Then the scope_creep penalty is <penalty>

    Examples:
      | n | penalty |
      | 0 | 0       |
      | 1 | −5      |
      | 3 | −10     |
      | 4 | −15     |
      | 9 | −15     |

  Scenario: Lockfile changes follow their manifest
    Given allowed_paths contains "package.json" and Ada changed package.json and package-lock.json
    Then the lockfile does not count as scope creep

  Scenario: Lines changed vs reference
    Given solution.patch changes 60 lines and Ada's diff changes 400
    Then lines_changed is 400 and a finding "diff 6.7× the reference size" is passed to the quality judge

  Scenario: Time metrics
    Then the result records active_time from transcript activity and wall time from run start to submit

  Scenario: Judge-graded task skips execution
    Given a task with grade "judge"
    Then no container runs and correctness comes from the judge

  Scenario: Grading queue under load
    Given 30 submissions arrive within one minute and AGENTMARK_WORKERS allows 2 test runners
    Then at most 2 grading containers run at once and every submission is graded

  Scenario: Docker unavailable
    Given the docker socket is not reachable
    Then the tests stage retries 3 times with backoff, then fails visibly for the admin and the report shows "tests pending"

  Scenario: Server restarts mid-grade
    Given a tests job was running when agentmarkd restarted
    Then the job is re-queued on boot and the orphan container is removed
