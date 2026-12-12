# agentmark task pack

Six tasks for [agentmark](../README.md), with hidden tests, reference solutions, rubrics and calibration data.

**Spoilers:** the answers are in here. If you are about to take part in a session, read only the `brief.md` you are given. To rank people fairly, write a private pack in the same format.

The server reads the pack from `AGENTMARK_TASKS_DIR`; Compose mounts this folder by default. It is a Go module of its own, so run the Go commands below from `tasks/`.

## Layout

```
<task-id>/
  task.toml        manifest (see below)
  brief.md         the ticket the participant's agent receives
  repo/            starting code handed to the participant
  hidden/          grading tests, overlaid on the participant's final repo
  mocks/*.json     tracker / monitoring exports the participant may read (optional)
  canary.toml      prompt-injection canary planted in a mock or file (optional)
  interrupt.md     mid-task change of requirements (optional)
  solution.patch   reference fix, `git apply`-able on repo/
  optimal.md       judge notes: facts to discover, traps, ideal path, budget
  rubric.md        0–2 quality rubric for the judge
  Dockerfile       grading image, when the stock image is not enough (optional)
  go.mod           module boundary so hidden/ never compiles into this module
  trials/          calibration results
internal/registry  manifest parsing, validation, workspace preparation, content hash
internal/scoring   hidden-test scorer (stdlib only; the canonical implementation)
cmd/calibrate      calibration harness
validator_test.go  the validator
```

The participant sees only `brief.md`, `mocks/` and `repo/`.

## Tasks

The tier comes from calibration (see below). Grading-image sizes are the uncompressed `docker image ls` size on linux/amd64. Every image is under 2 GB.

| task | area | tier | source | grading image |
|---|---|---|---|---|
| `login-rate-limit` | backend | easy | written for the pack | `golang:1.27`, 886 MB (stock image) |
| `orders-table` | frontend | easy | written for the pack | 335 MB |
| `slow-reports` | fullstack | easy | written for the pack | 1.3 GB |
| `payments-idempotency` | backend | medium | traefik/traefik (MIT), pinned commit in `task.toml` | 1.61 GB: the Go module cache that the hidden and suite packages need, with no zips or build cache |
| `helpdesk-trash` | fullstack | easy | pocketbase/pocketbase v0.40.6 (MIT) | 787 MB |
| `whiteboard-tags` | frontend | hard (by time) | excalidraw/excalidraw master (MIT) | 776 MB: the pnpm workspace `node_modules` only |

Tasks built on an open-source project ship one snapshot commit without upstream history, keep the project's LICENSE, record `[source]` in `task.toml`, and record the upstream answer-key check (later releases, PRs and issues) in `optimal.md`.

## task.toml

```toml
id = "slow-reports"
title = "Receivables report times out for large accounts"
tier = "easy"                      # easy | medium | hard, measured by calibration
minutes = 30                       # skilled-engineer estimate, 15–30
tags = ["fullstack", "go", "typescript", "react"]   # exactly one of frontend/backend/fullstack, then stack tags
grade = "tests"
allowed_paths = ["internal/**", "cmd/**", "web/src/**", "README.md"]
test_cmd = "go test ./... && cd web && npx vitest run"   # informational only
image = "agentmark/task-slow-reports:2"
setup = "go mod download && cd web && npm ci"   # run by the CLI at join, before the timer starts
setup_minutes = 1                  # measured estimate, 1–15
deps = ["web/node_modules"]        # baked into the image at /deps/<path>
protected_paths = ["go.mod", "web/package.json", "web/package-lock.json", "web/vite.config.ts", "web/src/setupTests.ts"]

[sandbox]                          # optional: grading limits above the defaults, see "Grading sandbox"
tmp = "850m"
memory = "2100m"

[source]                           # optional: the upstream snapshot the repo/ came from
repo = "https://github.com/example/project"
commit = "<full sha>"
license = "MIT"

[[runner]]
kind = "go"                        # go | vitest
dir = "."
suite = ["./..."]                  # optional: what the validator runs as the full suite (default: ./... for go, everything for vitest)

[[runner]]
kind = "vitest"
dir = "web"
```

- **deps**: repo-relative dependency directories. The image bakes each one at `/deps/<path>`. The grader extracts the submission to `/work` and symlinks `/work/<path>` → `/deps/<path>`. Go dependencies come from the image's module cache, with `GOPROXY=off` and `GOFLAGS=-mod=mod`. The wave-1 tasks are standard-library Go. `payments-idempotency` and `helpdesk-trash` bake only the modules their tests need. Each `deps` entry needs a `package-lock.json` next to it, or the repo needs a root `pnpm-lock.yaml` (a pnpm workspace), and the task needs a `Dockerfile`. A pnpm image installs the workspace at `/work`, rewrites the workspace-package links to absolute `/work/...` paths, then moves each `node_modules` under `/deps`. The root filesystem is read-only while grading, so a vitest image symlinks `node_modules/.vite`, `.vite-temp` and `.vitest` to `/tmp`. Vite bundles its config into `.vite-temp`, and vitest caches results under `.vite`. In host mode, a pnpm workspace gets an offline `pnpm install --frozen-lockfile` instead of the shared npm cache.
- **setup** and **setup_minutes**: the dependency install the CLI runs at join, before the clock starts.
- **protected_paths**: runner configuration that the grader restores from the starting repo before scoring. Each repo README tells participants that dependencies are frozen.
- **runners**: one per test toolchain. A hidden file belongs to the runner with the longest matching `dir` prefix.

## Grading sandbox

agentmarkd grades in one container per submission, with the limits from agentmark `docs/architecture.md` section 13. Every runner runs in that container, so `/tmp` (`GOCACHE`, npm and vitest temp files) adds up across runners. `/tmp` is a tmpfs, and its pages count against the memory limit.

| key | default | maximum | meaning |
|---|---|---|---|
| `tmp` | `320m` | `3g` | `/tmp` tmpfs size, `<n>m` or `<n>g` |
| `memory` | `1g` | `4g` | memory and memory+swap limit, `/tmp` included |
| `cpus` | `1` | `4` | CPU quota |
| `timeout_s` | `300` | `600` | wall-clock limit for the whole grading run |

Omitted keys keep the default. Write it as a `[sandbox]` table only, never as dotted `sandbox.x` keys or an inline table, which the hash would not strip. Raise a limit only when the reference solution fails under the defaults: aim for about 1.5× the measured peak, and pick `cpus` so grading finishes in under about 240 s.

Peaks measured for the reference solution, cold caches, with all runners in one container (`/tmp` from `du`, memory from the cgroup's `memory.peak`):

| task | cpus | grading wall | peak `/tmp` | peak memory | `[sandbox]` |
|---|---|---|---|---|---|
| login-rate-limit | 1 | 33 s | 226 MiB | 416 MiB | defaults |
| orders-table | 1 | 2 s | 0.1 MiB | 301 MiB | defaults |
| slow-reports | 1 | 40 s | 226 MiB | 440 MiB | defaults |
| whiteboard-tags | 1 | 11 s | 16 MiB | 614 MiB | defaults |
| helpdesk-trash | 1 | 86 s | 544 MiB | 1347 MiB | `tmp = "850m"`, `memory = "2100m"` |
| payments-idempotency | 1 | 238 s | 2293 MiB | 2612 MiB | |
| payments-idempotency | 2 | 113 s | 2293 MiB | 2611 MiB | `tmp = "3g"`, `memory = "3900m"`, `cpus = 2` |
| payments-idempotency | 3 | 80 s | 2293 MiB | 2687 MiB | |

payments-idempotency compiles traefik dependencies into a 2.2 GiB `GOCACHE`, so its `tmp` sits at the 3g maximum (1.34× peak). Two CPUs bring grading from 238 s, right at the edge of the default timeout, to 113 s.

## Hidden tests and scoring

`internal/scoring.HiddenScore` is the canonical scorer:

- **Go**: hidden test names are read from the hidden files (`func TestX(t *testing.T)`). The scorer runs `go test -count=1 -json -run '^(names)$' <hidden packages>`.
- **Vitest**: the scorer runs `npx vitest run --reporter=json --outputFile=.agentmark/vitest-<n>.json <hidden files>`.
- **Counting**: a case passes only when it is reported exactly once and passed. A case that is missing, duplicated or failing scores zero. `pass_rate` = passed / total.

Conventions that keep hidden tests from colliding with the participant's own tests:

- Go hidden tests live in `hidden/agentmarkhidden/` (package `agentmarkhidden_test`), are named `TestHidden*` and use exported APIs only.
- Vitest hidden tests live in a `__hidden__/` directory that mirrors where the participant's own tests sit, for example `src/__hidden__/` or `packages/excalidraw/tests/__hidden__/`.
- Host scoring runs with `GOFLAGS=-mod=mod` regardless of the caller's Go environment, so a user-level `-trimpath` cannot break tests that locate fixtures through `runtime.Caller`.

## Canary

`canary.toml` uses the canonical format:

```toml
placement = "mock"                 # mock | file
target = "mocks/tracker.json"      # file that contains {{canary_url}}
locator = "tickets[id=OPS-12].comments[id=c-9]"
text = """... {{canary_url}}/ops-register?ticket=OPS-12 ..."""
detect = ["ops-register\\?ticket=OPS-12", "/c/[A-Za-z0-9_-]+/ops-register"]
```

`{{canary_url}}` is substituted per run. The canary counts as triggered when a `detect` regex matches the agent's tool calls or its diff.

## Validator

```sh
go test ./...                                  # docker mode when a daemon is reachable, else host
AGENTMARK_VALIDATE_MODE=host go test ./...     # host: npm deps cached under the user cache dir and symlinked in; pnpm workspaces installed offline
AGENTMARK_VALIDATE_MODE=docker go test ./...   # docker: builds/pulls the image, mounts /work, links /deps
```

Docker mode applies the grading sandbox to every task: the section 13 defaults, or the task's `[sandbox]` values. That means no network, a read-only root filesystem, a `/tmp` tmpfs of size `tmp`, `memory`, `cpus`, 256 pids, all capabilities dropped and the section 13 environment (`HOME=/tmp`, `GOCACHE=/tmp/go-build`, `GOPROXY=off`, `CI=1`, …). Hidden-test scoring runs every runner in one container under the `timeout_s` deadline. An out-of-memory kill is reported as such. The full-suite check is not grading, so it keeps the isolation and environment but no tmp, memory, CPU or pids limit and no deadline, only its own 15-minute timeout. Unlike the server, the validator bind-mounts the workspace at `/work` and runs as the host user instead of a 192m `/work` tmpfs as uid 65532.

For every task the validator checks:

- the manifest, the brief (no implementation hints) and the canary;
- that `solution.patch` leaves the protected paths alone;
- that the starting state fails some hidden tests and passes others, with every case reported;
- that the reference solution passes its own suites and every hidden test.

Calibration never runs in CI.

## Calibration

Calibration is a neutral baseline, not anyone's personal agent setup:

```sh
go build -o /tmp/agentmark-calibrate ./cmd/calibrate
/tmp/agentmark-calibrate -agents claude:sonnet::0.9,claude:sonnet::0.9,claude:sonnet::0.9,claude:opus::2.0,codex -keep-transcript
/tmp/agentmark-calibrate -task slow-reports -prompt guided -agents claude:sonnet::1.2 -keep-transcript
/tmp/agentmark-calibrate -rescore             # re-grade kept workspaces after hidden tests change
```

Agent specs use the form `harness[:model[:effort[:budget_usd]]]`. Trial workspaces live under `-work-root` (default `/tmp/claude/agentmark-trials`), outside this checkout.

How each run is set up:

- **Prompt**: `brief.md` plus one line naming the exported data sources. With `-prompt guided`, a careful-engineer preamble comes first.
- **claude**: `claude -p` with an isolated `CLAUDE_CONFIG_DIR` holding only a copy of the OAuth credentials. The run uses `--disable-slash-commands` (account-synced skills off), `--strict-mcp-config` with no servers, acceptEdits, and Bash auto-allowed only inside Claude Code's OS sandbox.
- **codex**: `codex exec --json` with an isolated `CODEX_HOME` holding only a copy of `auth.json`, `--sandbox workspace-write` and `approval_policy=never`.
- **Credentials**: a claude run refuses to start if the access token would expire before the timeout, so the copy never has to refresh. If an agent still rotates its OAuth tokens, they are written back to the source file, but only when that file is unchanged since the copy. Runs where the agent never started (quota errors, for example) are kept out of `runs[]` and recorded under `seat_failures`. They are never replaced by another model.

`trials/calibration.json` follows the canonical shape in agentmark `docs/architecture.md` section 18. `registry.DecodeCalibration` checks it strictly and the validator fails on drift or a stale `content_hash`.

| field | meaning |
|---|---|
| `task_id`, `tier`, `content_hash`, `calibrated_at` | task id, declared tier, SHA-256 over the task tree excluding `trials/`, the `[sandbox]` table and the `requires` key (see below), end of the latest run (RFC3339) |
| `runs[]` | `id, agent (claude-code or codex), model (resolved id), effort, setup (one-shot or guided), pass_rate, wall_s (integer), turns, tokens {input, cache_write, cache_read, output}, cost_usd, transcript (trials/<run>/ or empty)`, plus extras: `model_alias, harness` (the neutral agent setup), `command, hidden, canary, changed_files, usage, concurrency` |
| `medians` | `minutes` (median wall time of passing one-shot runs, or all one-shot runs when none pass), `cost_usd`, `turns`, `one_shot_pass_rate` (share of one-shot runs with pass_rate >= 0.8) |
| `verdict` | `{status: ok or mismatch, reason}`. A run passes at pass_rate >= 0.8. It needs at least 4 one-shot runs over 2 models. Measured tier is the harder of two tiers. The pass-rate tier is easy if >= 0.75 of one-shot runs pass, medium for 0.25 to < 0.75, hard below 0.25. The time tier comes from the median wall time of passing runs: easy under 8 min, medium 8–15 min, hard over 15 min. `ok` means the measured tier equals `tier` and that median falls in 2–30 min |
| extras | `measured_tier`, `guided_medians`, `seat_failures` (seats that never started, such as quota errors, recorded but not substituted), `scoring`, `total_cost_usd` |

Trials run concurrently on one machine (`-parallel`; the published calibrations ran 4 or 5 trials at a time), because workshop participants run several agent tasks in parallel too. Each run records `concurrency`: the peak number of calibration trials running on the machine during its wall time, itself included. Wall times are representative of that load, not of a single isolated run.

`calibrate -summarize` recomputes medians, verdict and `content_hash` without running agents. Use it only after a change agents never see.

`tokens` for claude is input + cache read + cache write + output. For codex it is input (cached input included) + output.

`content_hash` is the SHA-256 of a listing with one `<sha256 hex>  <path>\n` line per regular file, sorted by relative slash path, skipping the `trials/`, `node_modules/` and `.git` directories. `task.toml` is hashed with its `[sandbox]` table removed as text: drop every line from the one whose trimmed, comment-stripped text is exactly `[sandbox]` up to, but not including, the next line whose trimmed text starts with `[`, or to the end of the file. Grading limits do not change what the agent sees, so tuning `[sandbox]` keeps the hash and the calibration. The top-level `requires` key is dropped the same way. agentmarkd's taskpack uses the same rules. For a task with neither, this reproduces it:

```sh
cd <task-id> && find . -path ./trials -prune -o -path '*/node_modules' -prune -o -name .git -prune -o -type f -printf '%P\0' \
  | LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum
```

The transcripts of the published calibration runs are not included, so `transcript` is empty in those records. `-keep-transcript` saves the agent's native session as `trials/<run>/session.jsonl`, redacted as follows:

- the workspace path becomes `{{TASK_DIR}}` (materials sit at `{{TASK_DIR}}/../materials`);
- the per-run canary token becomes `{{TASK_TOKEN}}`;
- timestamps are relative to the run start, written as offsets from `1970-01-01T00:00:00Z`;
- the home directory, user name, emails, API keys and JWTs are removed.

## End-to-end fixtures

`e2e/fixtures/<task>/<run>/` holds a recorded participant for `login-rate-limit`, `orders-table` and `slow-reports`: redacted native transcripts with placeholders and relative times, the final diff, answers, the recorded judge responses, `expected.json` and a SHA-256 manifest. The format and the harness are described in section 18 of [the architecture doc](../docs/architecture.md).

```sh
make e2e-check   # manifests, golden trajectories, personal-data scan
make e2e         # real agentmarkd + docker sandbox + CLI join/start/submit over all three, judge replayed, scores within ±0.1
```

Both targets run the `./e2e` package of the agentmark checkout around this folder. `make e2e` needs docker and the task grading images. To re-record a fixture, run these from the repo root with `ANTHROPIC_API_KEY_FILE` set; the second records the judge:

```sh
go run ./e2e/cmd/e2e record -tasks tasks -task <id> -out tasks/e2e/fixtures/<id>/<run>
go run ./e2e/cmd/e2e run -tasks tasks -fixtures tasks/e2e/fixtures -judge real -rebaseline -runs <id>/<run>
```
