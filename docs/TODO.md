# agentmark TODO

Each item is testable: it names the check that proves it. `[MVP]` ships for the first workshop; `[later]` does not. Task ids match the build plan. Spec: [architecture.md](architecture.md), `features/*.feature`.

## M0 Spec (T1a)

- [ ] [MVP] `features/*.feature`, `docs/architecture.md`, `docs/TODO.md`, `docs/open-questions.md` merged; README links them
- [ ] [MVP] Fable review findings resolved (R1)

## M1 Foundation (T1b)

- [ ] [MVP] `go.mod` (`github.com/Barney241/agentmark`, Go 1.27, PocketBase v0.40.x); `go build ./...` passes
- [ ] [MVP] `cmd/agentmarkd serve` boots PocketBase with all migrations from architecture §5 (collections, indexes, rules); test asserts each collection, unique index and rule
- [ ] [MVP] Config loader: required `AGENTMARK_PUBLIC_URL`; `*_FILE` variants win over env; test covers both
- [ ] [MVP] Task registry sync from read-only `AGENTMARK_TASKS_DIR` with validation reasons, fallback to baked `/examples/tasks`, `pack` recorded, snapshots under `pb_data/task_snapshots` (task_registry.feature)
- [ ] [MVP] `cmd/agentmark` stub with `version`; min-CLI check against `/api/am/version`
- [ ] [MVP] Multi-stage Dockerfile + `compose.yaml` per §20; `docker compose up` → `/api/am/version` 200 (deployment.feature: compose up, restarts, missing URL)
- [ ] [MVP] CI: `go vet`, `go test ./...` (incl. registry sync of `examples/tasks`), check that `examples/tasks/hello-api` is the only task folder, image build
- [ ] [MVP] `AGENTMARK_PB_ADMIN_UI=off` disables `/_/`; superuser bootstrap documented in README
- [ ] [MVP] AGENTS.md with build/test commands and the no-comments rule

## M2 Transcripts and cost (T2)

- [ ] [MVP] Claude parser: main + subagents, `message.id` dedup, usage buckets, `speed`, `service_tier`, `compact_boundary` (transcripts.feature usage/dup/compaction scenarios, golden files from T8 trials)
- [ ] [MVP] Codex parser: `session_meta`, `turn_context` (model, effort), `token_usage_record` with fallback to `token_count`; cached input not double counted
- [ ] [MVP] Cursor parser best effort; agents without usage marked `unpriced`
- [ ] [MVP] Discovery algorithm §9: root commit via `git rev-list --max-parents=0 --all`, window, token fallback, parent links, custom roots, `--transcripts`
- [ ] [MVP] Multi-task transcript attribution and even split of shared tokens
- [ ] [MVP] Time stitching of cross-provider agents (`parent_link = time`)
- [ ] [MVP] Normalized trajectory v1 writer/reader with size limits and truncation markers; schema round-trip test
- [ ] [MVP] Redaction rules §11 incl env values, home/user paths, `amd_` tokens; scoring evidence never redacted (privacy.feature outline)
- [ ] [MVP] Cost per event and per task, glob price match, `default` row + `unpriced_model` flag (cost_context.feature arithmetic scenarios)
- [ ] [MVP] Context metrics: peak context, peak ratio, compactions, cache hit, total tokens
- [ ] [MVP] Brute-force signals: parallel attempts, retry loop, tokens per line, max effort on tiny diff
- [ ] [MVP] `model_prices` seed migration from vendored `internal/cost/prices.json` + admin overrides kept on refresh

## M3 Participant loop and API (T3)

- [ ] [MVP] `POST /api/am/join` roster claim, case-insensitive email, uniform 404, rate limit (identity.feature)
- [ ] [MVP] Device tokens hashed; `link` / `link/claim` with 10-min one-use codes; admin approve/reset
- [ ] [MVP] `POST /api/am/start` idempotent; assignment modes `same` / `per_participant`; tier mix + tag filter + tracks; deadline = min(start + box, closes_at) (sessions.feature)
- [ ] [MVP] Git bundle per assignment with unique root commit; `/bundle` owner-only; CLI clone + verify + re-clone missing dirs
- [ ] [MVP] TASK.md footer (token, deadline, MCP URLs + bearer); `agentmark mcp` snippets for Claude Code, Codex, Cursor
- [ ] [MVP] `agentmark status` with server clock and interrupts
- [ ] [MVP] `agentmark submit`: diff vs root incl untracked, exclusions, questions, preview, consent, `--show`, `--yes`, idempotency key, size budget (submission.feature)
- [ ] [MVP] `POST /api/am/submissions`: unique per assignment_task, 120 s grace, 409/413/422 paths, server re-redaction
- [ ] [MVP] Expire job at deadline → status `expired`, score 0, feed event
- [ ] [MVP] Interrupt delivery: scheduled + manual, tracker comment, TASK.md update on re-start, skip after submit
- [ ] [MVP] `agentmark delete` + `DELETE /api/am/me` purge within 1 h; retention purge job
- [ ] [MVP] Admin API (`/api/am/admin/*`): secret login with constant-time compare, cookie sessions, Origin check, per-IP + global lockout, logout, `admin_disabled` when unset (admin.feature auth scenarios)
- [ ] [MVP] Admin API endpoints for sessions, roster (CSV + paste), devices, tasks enable/disable, monitor + admin SSE stream, submissions, regrade, rejudge, override with reason, flags + dismiss, prices, settings, data deletion, audit log listing
- [ ] [MVP] `audit_log` written for every admin action incl failed logins; no update/delete route (test enumerates routes)
- [ ] [later] GitHub OAuth public sessions, one account per GitHub id

## M4 Grading and scoring (T4)

- [ ] [MVP] Docker Engine API runner with every flag in §13; tar via stdin; AutoRemove; orphan cleanup on boot (grading.feature sandbox, fork bomb, memory, read-only, timeout)
- [ ] [MVP] Task image build/pull at sync, `agentmark-task/<id>:<hash12>`
- [ ] [MVP] Reporter injection + parsers: `go test -json` (subtests roll up), vitest JSON (hidden files only), exit-code fallback
- [ ] [MVP] Rules: tests_touched, scope_creep tiers, lockfile exemption, lines_changed vs reference, active/wall time, provenance, solution_lookup
- [ ] [MVP] Job queue over `jobs`: concurrency limits, 3 retries with backoff, restart re-queue
- [ ] [MVP] Scoring §16 incl gate, log-scale cost/time, medians with calibration fallback, provisional flag, recompute on new peers, freeze on close, clamp, override (scoring.feature worked example to 3 decimals)
- [ ] [MVP] Multitasking metrics: overlap, idle gaps, interrupt latency
- [ ] [MVP] `reports.doc` and `board_rows` projections updated after every stage

## M5 Judge and injection (T5)

- [ ] [MVP] anthropic-sdk-go client, key from env or file, model precedence session → settings → env → default `claude-sonnet-5-5`
- [ ] [MVP] Quality, process, understanding (and correctness for `grade = judge`) calls with forced tool schemas, temperature 0, refs validated against the trajectory and diff
- [ ] [MVP] Cached prefix per task (system + materials) with `cache_control`; test asserts identical prefix bytes across participants
- [ ] [MVP] Trajectory digest ≤ 120k tokens
- [ ] [MVP] Canary outcome followed/flagged/ignored with priority followed > flagged (safety.feature)
- [ ] [MVP] Injection screen in every call + `injection_confirm`; confirmed → 0 + badge + feed; planted strings excluded
- [ ] [MVP] Failure handling: schema retries, API backoff, `failed` stage, provisional scores, regrade/rejudge
- [ ] [later] Task-specific understanding questions (`questions.toml`)

## M6 Web (T6)

- [ ] [MVP] Static pages in `web/` served via embed.FS; vendored PB JS SDK; no CDN; JS < 150 KB per page
- [ ] [MVP] Design system: tokens, light/dark + toggle, mobile at 375 px, skeleton/empty/error states, axe-core clean (web_pages.feature)
- [ ] [MVP] `/s/{code}` leaderboard with realtime rows, live cost, provisional markers, private-board message (realtime.feature)
- [ ] [MVP] `/s/{code}/projector` top 10, countdown, feed ticker
- [ ] [MVP] Feed with all event kinds
- [ ] [MVP] `/r/{slug}` report: header, task cards, findings with turn refs, setup feedback, charts (cost over time, quality vs cost, cost per passing test, context), signals, multitasking timeline, live fill-in, deleted/not-found states, OG tags (report.feature)
- [ ] [MVP] `/tasks` registry with filters and calibrated stats
- [ ] [MVP] Admin pages: login, sessions (create/edit/open/stop/close), roster, task registry, live monitor, submissions (view/regrade/rejudge/override), flags, pricing + judge settings, data retention/delete, audit log — same design (admin.feature pages)
- [ ] [MVP] Screenshots of every page in light and dark for the final report

## M7 Mock MCP, canary, watch (T7)

- [ ] [MVP] Streamable-HTTP MCP server per §8 for tracker, errors, sql (SELECT-only, 500 rows, 1 s), docs; bearer per assignment_task; every call logged (task_materials.feature outline)
- [ ] [MVP] Canary rendering into file or mock item placements; `/c/{token}/…` uniform `ok`; hit logging; window attribution
- [ ] [MVP] `agentmark watch`: opt-in, 15 s deltas, cursor resume, offline buffer, new-transcript pickup, interrupt display (live_watch.feature)
- [ ] [MVP] `POST /api/am/live/{id}` → `live_metrics`, board live cost, live canary detection, delete deltas on submit

## M8 Task content (T8, in progress; real tasks in private `Barney241/agentmark-tasks`)

- [ ] [MVP] In `agentmark-tasks` at repo root: `login-rate-limit` (backend, Go), a frontend TypeScript task, `slow-reports` (fullstack) in the §7 format
- [ ] [MVP] `agentmark-tasks` validator module (`go test ./...` in its CI): hidden tests fail on repo/, pass with solution.patch, required files, brief denylist, canary placeholder
- [ ] [MVP] Blind calibration runs → `trials/calibration.json` per §18; tiers stand or are adjusted
- [ ] [MVP] One redacted representative transcript per task under `trials/` (private repo)
- [ ] [MVP] Public `examples/tasks/hello-api`: tiny non-secret task in the §7 format; hidden tests fail on repo/ and pass with solution.patch (checked in public CI)
- [ ] [MVP] Compose mounts `./agentmark-tasks` read-only at `/tasks`; README documents cloning the private pack (deployment.feature)
- [ ] [later] Grow the registry to ~20 tasks across areas and tiers

## M9 Distribution (T10)

- [ ] [MVP] `.goreleaser.yaml`: agentmark linux/darwin amd64+arm64, windows amd64 zip; agentmarkd linux amd64+arm64; checksums; ghcr image
- [ ] [MVP] `scripts/install.sh` template rendered at `/install.sh` with URL + release baked; checksum verify; bin dir fallback; PATH hint; join when a code is passed (install.feature)
- [ ] [MVP] Release workflow on tag push
- [ ] [later] npm wrapper package

## M10 End-to-end proof (T9)

- [ ] [MVP] Fixture participant for `hello-api` in `e2e/fixtures/` (redacted, `/home/participant`), SHA-256 manifest; real-task fixtures stay in `agentmark-tasks`
- [ ] [MVP] Public CI e2e on `hello-api`; `agentmark-tasks` CI runs the same e2e over its 3 tasks with itself as `AGENTMARK_TASKS_DIR`: join → start → submit via the CLI against a real agentmarkd, real sandbox, stubbed judge; scores within ±0.1; report + board verified (trial_runs.feature)
- [ ] [MVP] Golden trajectories for parser regression
- [ ] [MVP] Manual live e2e workflow with real agents and judge
- [ ] [later] Public mode hardening: separate grading host or gVisor/rootless runtime
