# agentmark TODO

Each item is testable: it names the check that proves it. `[MVP]` ships for the first workshop; `[later]` does not. Task ids match the build plan. Spec: [architecture.md](architecture.md), `features/*.feature`.

Ownership: every package registers its routes, CLI commands and job handlers from its own files through the T1b registries (architecture §1), and owns the admin routes for the data it writes. `Needs` lists what must land first; stubs from T1b unblock everything else.

## M0 Spec (T1a)

- [ ] [MVP] `features/*.feature`, `docs/architecture.md`, `docs/TODO.md`, `docs/open-questions.md` merged; README links them
- [ ] [MVP] Fable review findings resolved (R1)

## M1 Foundation (T1b)

Needs: M0.

- [ ] [MVP] `go.mod` (`github.com/Barney241/agentmark`, Go 1.27, PocketBase v0.40.x); `go build ./...` passes
- [ ] [MVP] Registries in `internal/registry`: HTTP routes (participant, admin, public), CLI commands, job handlers by kind, flag providers; a test registers a fake of each and sees it wired
- [ ] [MVP] `flags` collection + aggregate `GET /api/am/admin/flags` and `POST /api/am/admin/flags/{id}/dismiss` over registered providers (admin.feature flags)
- [ ] [MVP] `results` write helper: update own fields only, in a transaction that re-reads the row; concurrency test with two stages writing at once
- [ ] [MVP] Shared types in `internal/model`: records of §5 and trajectory v1 of §10 (incl `added_line_hashes`); JSON round-trip test
- [ ] [MVP] Stub interfaces with no-op implementations: `discover.Finder`, `cost.Pricer`, `grade.Runner`, `judge.Judge`, `canary.Renderer`, `canary.Detector`, `taskpack.Scorer`; owners replace them without editing T1b files
- [ ] [MVP] `cmd/agentmarkd serve` boots PocketBase with all migrations from §5 (collections, indexes incl the partial one-run index, rules: `tasks` null, public projections only); test asserts each collection, unique index and rule
- [ ] [MVP] Config loader: required `AGENTMARK_PUBLIC_URL`; `*_FILE` variants win over env; `AGENTMARK_TRUSTED_PROXY_HEADERS` sets PocketBase's trusted proxy; PB rate-limit rules of §6; test covers each
- [ ] [MVP] `taskpack` (public package): task.toml format incl `[[runner]]`, `deps`, `protected_paths`, T8 canary.toml; loader + validation reasons; `content_hash` excluding `trials/`; `Scorer` interface stubbed (task_registry.feature invalid-definition outline)
- [ ] [MVP] Task registry sync from read-only `AGENTMARK_TASKS_DIR`, fallback to baked `/examples/tasks`, `pack` recorded, snapshots under `pb_data/task_snapshots`, `GET /api/am/tasks` public projection for `public = true` (task_registry.feature)
- [ ] [MVP] `cmd/agentmark` stub with `version`; min-CLI check against `/api/am/version`
- [ ] [MVP] Multi-stage Dockerfile (`ARG VERSION`, `/pb_data` created and chowned before `VOLUME`, copies only `examples/tasks`) + `compose.yaml` per §20; `docker compose up` → `/api/am/version` 200 (deployment.feature)
- [ ] [MVP] Public `examples/tasks/hello-api`: tiny non-secret Go task in the §7 format, `public = true`; a Go test applies hidden/ to repo/ (fails) and to repo/ + solution.patch (passes) until M4's `pack validate` replaces it
- [ ] [MVP] CI: `go vet`, `go test ./...` (incl the hello-api fail→pass test), check that `hello-api` is the only task folder in the repo and in the image build context, image build; `agentmarkd pack validate examples/tasks` step added once M4 lands
- [ ] [MVP] `AGENTMARK_PB_ADMIN_UI=off` disables `/_/`; superuser bootstrap documented in README
- [ ] [MVP] AGENTS.md with build/test commands and the no-comments rule

## M2 Transcripts and cost (T2)

Needs: M1 (types, `cost.Pricer` and `discover.Finder` interfaces).

- [ ] [MVP] Claude parser: main + subagents, `message.id` dedup, usage buckets, `speed`, `service_tier`, `compact_boundary` (transcripts.feature usage/dup/compaction scenarios, golden files from T8 trials)
- [ ] [MVP] Codex parser: `session_meta`, `turn_context` (model, effort), `token_usage_record` with fallback to `token_count`; cached input not double counted
- [ ] [MVP] Cursor parser best effort; agents without usage marked `unpriced`
- [ ] [MVP] `added_line_hashes` for every edit-like tool call, computed after redaction and before truncation (transcripts.feature)
- [ ] [MVP] Discovery algorithm §9: root commit via `git rev-list --max-parents=0 --all`, window, token fallback, parent links, custom roots, `--transcripts`
- [ ] [MVP] Multi-task transcript attribution and even split of shared tokens (copied per task with `shared: true`)
- [ ] [MVP] Time stitching of cross-provider agents (`parent_link = time`)
- [ ] [MVP] Trajectory v1 writer/reader with size limits and truncation markers; schema round-trip test
- [ ] [MVP] Redaction rules §11 incl env values, home/user paths, `amd_` tokens; scoring evidence never redacted (privacy.feature outline)
- [ ] [MVP] Cost per event and per task, glob price match, `default` row + `unpriced_model` flag, `cost_incomplete` when any agent is unpriced (cost_context.feature)
- [ ] [MVP] Context metrics: peak context, peak ratio, compactions, cache hit, total tokens
- [ ] [MVP] Brute-force signals: parallel attempts, retry loop, tokens per line, max effort on tiny diff
- [ ] [MVP] `model_prices` seed migration from vendored `internal/cost/prices.json` (regenerated per release from LiteLLM, no runtime fetch); admin rows kept across releases
- [ ] [MVP] Admin routes: prices list/edit + recompute metrics (admin.feature pricing)

## M3 Participant loop, sessions and admin auth (T3)

Needs: M1 (registries, migrations), M2 (discover, redact for `submit`).

- [x] [MVP] `POST /api/am/join` roster claim, case-insensitive email, uniform 404, 409 `deleted` for tombstones, failed joins per (IP, code) capped at 30/min via `auth_failures` (identity.feature)
- [x] [MVP] Device tokens hashed; `link` / `link/claim` with 10-min one-use codes; admin approve; admin reset → run `status = reset`, board row removed, fresh run on next start
- [x] [MVP] `POST /api/am/start` idempotent; same tasks for everyone; tier mix + tag filter + tracks; deadline = min(start + box, closes_at) (sessions.feature)
- [x] [MVP] Git bundle per assignment with unique root commit; committed files hold neither root commit nor deadline; `/bundle` owner-only; CLI clone + `rev-list` verify + re-clone missing dirs
- [x] [MVP] TASK.md footer (token, single `/mcp` URL + bearer + tool names); `agentmark mcp` snippets for Claude Code, Codex, Cursor
- [x] [MVP] `agentmark status` with server clock, deadline and interrupts
- [x] [MVP] `agentmark submit`: diff vs root incl untracked, honors `.gitignore`, agent/editor config exclusions + `setup_files`, questions, preview, consent, `--show`, `--yes`, idempotency key, size budget (submission.feature, grading.feature config scenario)
- [x] [MVP] `POST /api/am/submissions`: unique per assignment_task, 120 s grace, 422 `unsafe_diff` for modes 120000/160000, absolute or escaping paths, other 409/413/422 paths, server re-redaction
- [x] [MVP] Expire job at deadline + 120 s → status `expired`, score 0, feed event (queues T4's `score` job; T4 writes the 0)
- [x] [MVP] Interrupt job: scheduled + manual, tracker comment, TASK.md update on re-start, skip after submit (tracker comment lands with the mock MCP sources, T7/T8)
- [x] [MVP] `agentmark delete` + `DELETE /api/am/me`: tombstone and queue the purge job (T4 purges)
- [x] [MVP] Admin auth in `internal/admin`: secret login with constant-time compare, cookie sessions, Origin check, PB rate limit + growing per-IP delay (no global lock), logout, `admin_disabled` when unset (admin.feature auth scenarios)
- [x] [MVP] Admin routes for T3 data: sessions CRUD/open/stop/close, roster (CSV + paste), devices revoke/approve, participant reset/delete, interrupts, monitor (polled every 5 s), settings, audit listing
- [x] [MVP] `audit_log` written for every admin action incl failed logins; no update/delete route (test enumerates routes)
- [ ] [later] GitHub OAuth public sessions, one account per GitHub id

## M4 Grading and scoring (T4)

Needs: M1 (`taskpack`, `grade.Runner`, job registry), M2 (metrics), M7 (`results.canary` written; stub until then).

- [ ] [MVP] Workspace tar from a git index (read-tree root, apply diff, reset `protected_paths`, add hidden/, `git archive`), never a checkout (grading.feature)
- [ ] [MVP] Docker Engine API runner with every flag in §13: tmpfs /work 192m + /tmp 320m, `deps` symlinks to `/deps`, cache env, `GOPROXY=off`, 300 s timeout; AutoRemove; orphan cleanup on boot (grading.feature sandbox, fork bomb, memory, read-only, timeout)
- [ ] [MVP] Port T8's scorer into `taskpack`: static case discovery from hidden/, go `-json -run` per module, vitest JSON `outputFile`, exactly-once rule; grader, `pack validate` and `pack calibrate` call it (grading.feature runner scenarios)
- [ ] [MVP] `agentmarkd pack validate <dir>` through the same runner and limits: fails on repo/, passes with solution.patch within 150 s, deps present, Go module mode resolvable, brief denylist, canary renders; enable the step in public CI
- [ ] [MVP] `agentmarkd pack calibrate <dir>/<id>`: port T8's trial harness (blind dir, isolated `CLAUDE_CONFIG_DIR`/`CODEX_HOME`, cost cap) onto the `taskpack` scorer; writes the §18 calibration.json (calibration.feature, trial_runs.feature)
- [ ] [MVP] Purge job: delete purge within 1 h and retention purge after `retention_days`, incl `results.judge` raw JSON (privacy.feature)
- [ ] [MVP] Task image build/pull at sync, `agentmark-task/<id>:<hash12>`
- [ ] [MVP] Rules: tests_touched, shadowed_hidden_test, test_tamper evidence, scope_creep tiers + exclusions, lockfile exemption, lines_changed vs reference, active/wall time, provenance from `added_line_hashes` (admin review < 50%, zero only with no transcript), solution_lookup
- [ ] [MVP] Worker runtime over `jobs`: concurrency limits, 3 retries with backoff, restart re-queue
- [ ] [MVP] Scoring §16 incl gate, log-scale cost/time, neutral cost_pts for unpriced, canary points read from `results.canary`, confirmed test_tamper → correctness 0, medians with calibration fallback, provisional flag, recompute on new peers, freeze on close, clamp, override (scoring.feature worked example to 3 decimals)
- [ ] [MVP] Multitasking metrics: overlap, idle gaps, interrupt latency
- [ ] [MVP] `reports.doc` and `board_rows` projections after every stage; `report_id` only after session close; hidden case names and log tails admin-only (report.feature)
- [ ] [MVP] Admin routes for T4 data: submissions list/detail, regrade, override with reason
- [ ] [MVP] Tamper flag provider: writes `flags` rows, re-scores on dismiss

## M5 Judge and injection (T5)

Needs: M1 (`judge.Judge`, job registry), M4 (rules evidence, scoring hook).

- [ ] [MVP] anthropic-sdk-go client, key from env or file, model precedence session → settings → env → default `claude-sonnet-5-5`; temperature from settings (unset = model default)
- [ ] [MVP] Quality (incl understanding answers and `test_tamper` check), process (incl `canary_flagged`) and correctness (`grade = judge`) calls with forced tool schemas, refs validated against the trajectory and diff
- [ ] [MVP] Per-call random data tag; cached prefix per task with `cache_control`; test asserts identical prefix bytes across participants
- [ ] [MVP] Trajectory digest ≤ 120k tokens
- [ ] [MVP] Injection screen in every call + `injection_confirm`; confirmed → 0 + badge + feed; planted strings excluded
- [ ] [MVP] Failure handling: schema retries, API backoff, `failed` stage, provisional scores
- [ ] [MVP] Admin route for T5 data: rejudge with model
- [ ] [MVP] Injection flag provider: writes `flags` rows, re-scores on dismiss
- [ ] [later] Task-specific understanding questions (`questions.toml`)

## M6 Web (T6)

Needs: M1 (projections), M3/M4/M5 admin routes (pages call them; mock JSON until then).

- [x] [MVP] Static pages in `web/` via embed.FS; vendored PB JS SDK; one shared admin ES module; no CDN, no build; JS < 150 KB per page
- [x] [MVP] textContent-only rendering of participant text; CSP `default-src 'self'` and nosniff on every response (report.feature XSS scenario)
- [x] [MVP] Design system: tokens, light/dark + toggle, mobile at 375 px, skeleton/empty/error states, axe-core clean (web_pages.feature)
- [x] [MVP] `/s/{code}` leaderboard with realtime rows, provisional markers, report links only after close, private-board message (realtime.feature)
- [ ] [MVP] Live cost and active agents on board rows: the page renders `live_cost_usd` and `active_agents` when present, but `board_rows` has no such fields and nothing writes them yet (section 5, live projection)
- [ ] [MVP] Browser steps still marked `not automated` in `test/acceptance/steps_web.go`: feed, reconnect, projector, empty/loading states, report formatting, share and OG tags
- [x] [MVP] `/s/{code}/projector` top 10, countdown, feed ticker
- [x] [MVP] Feed with all event kinds
- [x] [MVP] `/r/{slug}` report: header, task cards, findings with turn refs, setup feedback, charts, signals, `cost_incomplete` note, multitasking timeline, live fill-in, deleted/not-found states, OG tags (report.feature)
- [x] [MVP] `/tasks` public cards from `GET /api/am/tasks` with filters and calibrated stats
- [x] [MVP] Admin pages: login, sessions, roster, task registry (active/public), live monitor (5 s poll), submissions (view/regrade/rejudge/override), flags, pricing + judge settings, data retention/delete, audit log; same design (admin.feature pages)
- [x] [MVP] Screenshots of every page in light and dark for the final report

## M7 Mock MCP, canary, watch (T7)

Needs: M1 (registries, `canary.*` interfaces), M2 (trajectory for detection), M3 (live API auth).

- [x] [MVP] Single streamable-HTTP `/mcp` endpoint per task with namespaced tools over T8's fixture schemas (tracker, errors, sql, docs); bearer per assignment_task; only `tools/call` logged (task_materials.feature)
- [x] [MVP] `sql_query`: one SELECT/WITH statement, fresh in-memory connection, 500 rows, 1 s
- [x] [MVP] Canary rendering from T8's canary.toml (placement file/mock, locator, `{{canary_url}}`); `/c/{token}/…` uniform `ok`; hit logging; window attribution
- [x] [MVP] Canary outcome followed/flagged/ignored with priority followed > flagged, written to `results.canary` (safety.feature); T4 only reads it
- [x] [MVP] `agentmark watch`: opt-in, 15 s deltas, cursor resume, offline buffer, new-transcript pickup, interrupt display (live_watch.feature)
- [x] [MVP] `POST /api/am/live/{id}` → `live_metrics`, board live cost, live canary detection, delete deltas on submit
- [x] [MVP] Canary flag provider: writes `flags` rows and supplies canary hits to the aggregate route

## M8 Task content (T8; real tasks in private `Barney241/agentmark-tasks`)

Needs: M1 (`taskpack` format); M4 (`pack validate` and `pack calibrate`, ported from T8's scorer and harness). Until then T8's own scorer and harness are the reference T4 ports.

- [ ] [MVP] In `agentmark-tasks` at repo root: `login-rate-limit` (backend, Go), a frontend TypeScript task, `slow-reports` (fullstack) in the §7 format: `[[runner]]`, `deps` baked at `/deps`, `protected_paths`, per-task `go.mod`
- [ ] [MVP] Task images bake deps under `/deps/<path>` (not `/workspace` or `/work`); `agentmarkd pack validate .` green in `agentmark-tasks` CI from a pinned agentmark ref
- [ ] [MVP] Blind calibration runs with `agentmarkd pack calibrate` (built by T4) → `trials/calibration.json` in the §18 shape; tiers stand or are adjusted
- [ ] [MVP] Native transcripts per run under `trials/<run>/` with `{{TASK_DIR}}`/`{{TASK_TOKEN}}` placeholders and relative timestamps (private repo)
- [ ] [MVP] Compose mounts `./agentmark-tasks` read-only at `/tasks`; README documents cloning the private pack (deployment.feature)
- [ ] [later] Grow the registry to ~20 tasks across areas and tiers

## M9 Distribution (T10)

Needs: M1 (binaries build).

- [x] [MVP] `.goreleaser.yaml`: agentmark linux/darwin amd64+arm64, windows amd64 zip; agentmarkd linux amd64+arm64; checksums; ghcr image
- [x] [MVP] `scripts/install.sh` template rendered at `/install.sh` with URL + release baked; checksum verify; bin dir fallback; PATH hint; join with `</dev/tty` when a code is passed, print the command when there is no tty (install.feature)
- [x] [MVP] Release workflow on tag push
- [ ] [later] npm wrapper package

## M10 End-to-end proof (T9)

Needs: M2–M8.

- [ ] [MVP] Fixture participant for `hello-api` in `e2e/fixtures/`: native transcripts with `{{TASK_DIR}}`/`{{TASK_TOKEN}}` and relative times, diff, answers, SHA-256 manifest; real-task fixtures stay in `agentmark-tasks`
- [ ] [MVP] e2e harness substitutes the live task dir, token and start time after `agentmark start` and places fixtures under a temp config dir (trial_runs.feature)
- [ ] [MVP] Public CI e2e on `hello-api`; `agentmark-tasks` CI runs the same e2e over its 3 tasks with itself as `AGENTMARK_TASKS_DIR`: join → start → submit via the CLI against a real agentmarkd, real sandbox, stubbed judge; scores within ±0.1; report + board verified
- [ ] [MVP] Golden trajectories for parser regression
- [ ] [MVP] Manual live e2e workflow with real agents and judge; manual check of 200 board subscribers (realtime.feature `@manual`)
- [ ] [later] Public mode hardening: separate grading host or gVisor/rootless runtime
