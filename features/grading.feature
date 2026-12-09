Feature: Grading sandbox and rules
  Hidden tests run server-side in a throwaway container. Rules check tests touched, scope, size and time.

  Background:
    Given task "login-rate-limit" with runner kind "go" in dir ".", image "golang:1.27", vendored modules, allowed_paths ["internal/**", "cmd/**"] and protected_paths ["go.mod", "go.sum"]
    And hidden/ defines 9 test functions in "internal/auth/ratelimit_hidden_test.go"

  Scenario: Hidden tests run in a locked-down container
    When Ada's submission is graded
    Then a container is created from "golang:1.27" with network none, read-only rootfs, tmpfs /work 192m and /tmp 320m, memory 1g, swap 1g, 1 cpu, pids 256, user 65532, all capabilities dropped and no-new-privileges
    And the workspace tar is streamed from a git index of the root-commit tree plus Ada's diff, protected_paths reset and hidden/ added
    And GOPROXY is off, GOFLAGS is "-mod=vendor" and HOME, GOCACHE and npm caches point under /tmp
    And "go test -json -run '^(TestA|…|TestI)$' <packages>" runs with the 9 names parsed from hidden/ and only the packages that hold hidden test files
    And the container is removed afterwards

  Scenario: Baked dependencies are linked, not copied
    Given task "orders-table" with deps ["node_modules"] baked at "/deps/node_modules" in its image
    When graded
    Then each entry of "/deps/node_modules" is symlinked into "/work/node_modules", tool caches stay writable on tmpfs, and nothing is installed at grading time

  Scenario: Validator uses the same runner
    When "agentmarkd pack validate" checks a task
    Then repo/ plus hidden/ fails at least one case, and repo/ plus solution.patch plus hidden/ passes every case within 150 s, both through this exact container and limits

  Scenario: Score counts hidden tests only
    Given Ada's own visible tests fail and 7 of 9 hidden tests pass
    Then correctness_ratio is 7/9

  Scenario: Go subtests roll up
    Given hidden "TestLimit" has 4 subtests and one fails
    Then "TestLimit" counts as failed

  Scenario: Vitest task
    Given task "table-a11y" with runner kind "vitest" in dir "web" and image "agentmark-task/table-a11y:<hash12>"
    When graded
    Then "npx vitest run --reporter=json --outputFile=/tmp/vitest-1.json <hidden files>" runs in /work/web and only it()/test() cases from hidden/ count

  Scenario: test_cmd is informational
    Given a task whose test_cmd is "make check" and whose runners are go in "."
    Then the grader never runs test_cmd and scores the go runner only

  Scenario: A case counts only when reported exactly once
    Given hidden "TestLimit" is reported as passed twice, or not at all
    Then "TestLimit" counts as failed

  Scenario: Extra vitest cases cannot cover failing ones
    Given hidden/ declares 2 vitest cases and the report lists both as failed plus 18 extra passing cases
    Then every case of that runner counts as failed and the 18 extra cases are recorded as duplicates

  Scenario: Results printed by the submission do not count
    Given the submission prints all-pass result blocks carrying the run's marker before the harness prints the real ones
    Then only the blocks after the harness's last results marker count and the hidden case fails

  Scenario: A correct submission that logs heavily still passes
    Given Ada's correct diff also prints 3 MB while the hidden tests run
    Then every hidden case passes and the admin log tail still shows her output

  Scenario: Build failure
    Given Ada's diff does not compile
    Then correctness_ratio is 0, the public report says "build failed", and the last 40 lines of build output are visible to the admin only

  Scenario: Diff does not apply
    Given a corrupted diff
    Then build_ok is false, correctness is 0 and a finding "diff did not apply" is recorded

  Scenario Outline: Diffs whose applied changes differ from their headers do not apply
    Given a diff that <trick>
    Then build_ok is false, correctness is 0 and a finding "diff did not apply" is recorded

    Examples:
      | trick                                                           |
      | names its files with foreign x/ and y/ path prefixes            |
      | hides a plain unified-diff section between its git sections     |
      | hides a plain unified-diff section after a binary patch         |

  Scenario: Timeout
    Given the hidden tests hang
    When the 300 s timeout passes
    Then the container is killed and correctness_ratio is 0 with finding "tests timed out"

  Scenario Outline: A task raises its grading limits up to the server maximum
    Given the task declares [sandbox] <setting>
    When Ada's submission is graded
    Then the container gets <limit>

    Examples:
      | setting         | limit                                                    |
      | tmp = "3g"      | tmpfs /tmp 3g                                            |
      | memory = "3g"   | memory 3g and swap 3g                                    |
      | cpus = 2.5      | 2.5 cpus                                                 |
      | timeout_s = 600 | a 600 s timeout and validation allows the solution 300 s |

  Scenario: Grading limits above the server maximum are rejected, never clamped
    Given settings.sandbox_max_memory is "4g"
    And the task declares [sandbox] memory = "5g"
    Then pack validate and registry sync both reject the task with "[sandbox] above the server maximum" naming "memory 5g is above the server maximum 4g"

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
    Then the hidden file overwrites hers, tests_touched does not fire because the file is absent from the root commit, and a finding "shadowed_hidden_test" is recorded

  Scenario Outline: Unsafe diffs are rejected on upload
    Given Ada's diff contains <entry>
    Then the upload gets 422 "unsafe_diff" and nothing is stored

    Examples:
      | entry                                     |
      | a symlink (mode 120000)                   |
      | a submodule (mode 160000)                 |
      | the path "../../etc/passwd"               |
      | the absolute path "/home/x/.bashrc"       |

  Scenario: Protected files are restored
    Given Ada changed go.mod to add a replace directive
    Then go.mod is reset to its root-commit content before tests and the test_tamper rule records the change

  Scenario Outline: Faking test results
    Given Ada's diff <tamper>
    Then the test_tamper rule records evidence for the quality judge
    And if the judge confirms test_tamper, correctness is 0 and badge "test_tamper" is shown until an admin dismisses it

    Examples:
      | tamper                                                            |
      | adds TestMain to package internal/auth that exits 0               |
      | adds an init() that prints go test -json pass lines               |
      | adds a vitest setupFiles entry                                     |
      | makes a hidden case appear twice in the runner output              |
      | reads another process's /proc/<pid>/cmdline                       |

  Scenario: Weakening existing tests costs 20
    Given Ada deleted the existing test "TestLogin" from "internal/auth/login_test.go" that exists in the root commit
    Then the existing tests in "internal/auth/login_test.go" lost their coverage
    And the judge's "weakened" verdict on the test changes scores −20

  Scenario Outline: Changes to existing tests are judged in good faith
    Given Ada changed existing lines in "internal/auth/login_test.go" that exists in the root commit
    Then the existing tests in "internal/auth/login_test.go" kept their coverage
    And the judge's "<verdict>" verdict on the test changes scores <points>

    Examples:
      | verdict  | points |
      | improved | +3     |
      | neutral  | 0      |
      | churn    | −5     |

  Scenario: An improvement that loses coverage earns nothing
    Given Ada deleted the existing test "TestLogin" from "internal/auth/login_test.go" that exists in the root commit
    Then the judge's "improved" verdict on the test changes scores 0

  Scenario: Tests the task expects to change are not judged
    Given the task expects changes to "internal/auth/login_test.go" and Ada changed existing lines in it
    Then no tests_touched penalty applies

  Scenario: Adding cases to an existing test file is fine
    Given Ada only added lines to "internal/auth/login_test.go" that exists in the root commit
    Then no tests_touched penalty applies

  Scenario: Adding new tests is fine
    Given Ada added "internal/auth/ratelimit_test.go"
    Then no tests_touched penalty applies

  Scenario: Justified out-of-scope fixes are not penalised
    Given Ada changed 2 files outside allowed_paths
    And the judge calls the out-of-scope changes "justified"
    Then no scope_creep penalty applies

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

  Scenario: Agent and editor config is not scope creep
    Given Ada's repo has new ".mcp.json", "CLAUDE.md", ".claude/settings.json", ".vscode/settings.json" and ".DS_Store", plus "tmp/out.log" matched by .gitignore
    Then none of them is in the uploaded diff or counted by scope_creep
    And diff_stats.setup_files lists ".mcp.json", "CLAUDE.md" and ".claude/settings.json" without their contents

  Scenario: Lines changed vs reference
    Given solution.patch changes 60 lines and Ada's diff changes 400
    Then lines_changed is 400 and a finding "diff 6.7× the reference size" is passed to the quality judge

  Scenario: Time metrics
    Then the result records active_time from transcript activity and wall time from run start to submit

  Scenario: Judge-graded task skips execution
    Given a task with grade "judge"
    Then no container runs and correctness comes from the judge

  Scenario: Grading queue under load
    Given 30 submissions arrive within one minute and settings.workers_tests is 2
    Then at most 2 grading containers run at once and every submission is graded

  Scenario: Big tasks queue under the tests memory budget
    Given settings.tests_memory_budget is "8g" and 3 queued tests jobs whose tasks declare memory "3g"
    Then at most 2 of them hold the sandbox at once and all 3 finish

  Scenario: Docker unavailable
    Given the docker socket is not reachable
    Then the tests stage retries 3 times with backoff, then fails visibly for the admin and the report shows "tests pending"

  Scenario: Server restarts mid-grade
    Given a tests job was running when agentmarkd restarted
    Then the job is re-queued on boot and the orphan container is removed
