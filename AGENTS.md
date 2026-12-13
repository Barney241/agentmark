# agentmark: rules for agents and contributors

## Ground rules

- **Go only.** Server, CLI, tests, tooling and fixtures are Go. Makefile targets may only call `go` (plus `docker`/`docker compose` for the image). No shell, Python or Node scripts. The exceptions are `scripts/install.sh`, the POSIX sh installer the server serves at `/install.sh`, which must stay `shellcheck`-clean; `npm/`, the zero-dependency Node wrapper published as `@barney241/agentmark` and tested with `node --test`; `flake.nix`; and `scripts/agent-vault/`, the opt-in bash wiring for the agent-vault secrets broker (see `docs/agent-vault.md`), which no Makefile target calls.
- **No code comments.** Name things so the code reads on its own. Extract a function or type rather than explain one.
- **The spec is the source of truth.** `docs/architecture.md` and `features/*.feature` describe the behaviour. When you change a behaviour, update its feature file and the architecture doc in the same PR. Never change code to contradict the spec silently.
- **Tasks stay out of the image.** The task pack lives in `tasks/`, its own Go module with its own README. It is mounted at runtime and excluded from the docker build context; the image bakes in only `examples/tasks/hello-api`, and the image build fails if another task folder reaches it. After changing a file agents see, recalibrate; `content_hash` in `trials/calibration.json` must match.
- **Never commit secrets.** `secrets/` is gitignored except `secrets/README.md`. No API keys, admin secrets, tokens or `.env` files in commits, fixtures, logs or test output.

## Layout

| Path | What lives there |
|---|---|
| `cmd/agentmarkd` | server entrypoint (PocketBase + agentmark) |
| `cmd/agentmark` | participant CLI; one `cmd_<name>.go` per command, registered through `internal/registry/clicmd` |
| `internal/core` | server assembly: config wiring, PB settings, rate limits, status logs, version route, `pack` command |
| `internal/config` | env config (`AGENTMARK_*`, `*_FILE` secrets) |
| `internal/registry/...` | registries every feature plugs into: `routes`, `jobs`, `clicmd`, `packcmd`, `boot`, `flagprov` |
| `internal/wire` | one blank-import file per feature package, so `init()` registrations run |
| `internal/model` | shared record types and trajectory v1 |
| `internal/store` | field-scoped `results` updates and the admin audit helper |
| `internal/taskreg` | task registry sync, snapshots, public task list |
| `internal/flags` | aggregate admin flags routes (providers register in `internal/registry/flagprov`) |
| `internal/<feature>` | feature packages (grade, judge, canary, cost, discover, …) |
| `internal/apptest`, `internal/packtest` | test helpers: in-process app, fixtures, example task copies |
| `migrations` | PocketBase Go migrations for every collection |
| `internal/install` | `GET /install.sh`: renders `scripts/install.sh` with the server URL and release |
| `scripts` | `install.sh` template and its `embed.go` |
| `npm` | `@barney241/agentmark`: downloads, verifies, caches and runs the release binary (`node --test` in `npm/`) |
| `flake.nix` | Nix flake: `agentmark`, `agentmarkd`, `nix run`, `nix develop`; bump `vendorHash` when `go.mod` changes |
| `internal/web` | page routes, security headers, board meta; `devseed` and `devfixtures` build only with `-tags dev` |
| `web` | embedded static pages, CSS, ES modules, vendored PocketBase SDK |
| `taskpack` | public package: task.toml format, loading, validation, hashing, scorer/validator interfaces |
| `examples/tasks/hello-api` | the example task baked into the image |
| `tasks` | the task pack: six tasks, validator, calibration harness, e2e fixtures (separate Go module) |
| `docs` | architecture, participant and hosting guides, design, roadmap, README images |
| `features` | Gherkin spec, run by `test/acceptance` (godog) |
| `test/acceptance` | godog harness and step definitions |
| `test/examples`, `test/wiring` | example-task and registry wiring tests |
| `test/browser` | chromedp page tests (`-tags dev`, needs Chrome) |

Add a feature by implementing its package, registering routes/jobs/commands/providers from `init()`, and adding its file to `internal/wire` if missing. Do not edit another feature's package to plug in.

## Run locally

```sh
go test ./...
make build
AGENTMARK_PUBLIC_URL=http://localhost:8090 AGENTMARK_TASKS_DIR=./tasks AGENTMARK_EXAMPLES_DIR=./examples/tasks ./bin/agentmarkd serve
make up
make down
```

`docker compose up -d` works on a fresh clone with no secrets: the admin view and judge stay disabled and say so in the logs. See `docs/hosting.md` to enable them and to mount a task pack.

Web pages: `go run -tags dev ./cmd/agentmarkd dev seed` writes demo data; serve with `AGENTMARK_WEB_FIXTURES=1` to answer admin routes the server does not register. `go test -tags dev ./test/browser` runs axe-core, realtime, keyboard, phone-width, theme and private-board checks in Chrome (set `AGENTMARK_CHROME` if it is not on `PATH`); add `AGENTMARK_WEB_SHOTS=<dir>` for review screenshots, never committed. `make readme-shots` regenerates the README images in `docs/images` from the demo data; run it when those pages change.

Acceptance specs: `make acceptance` runs every feature file and prints passed/skipped/pending/undefined/failed counts per feature. Undefined and pending scenarios do not fail the run; failed ones do. Docker scenarios run only with `AGENTMARK_ACCEPTANCE_DOCKER=1` (`make acceptance-docker`); set `AGENTMARK_ACCEPTANCE_VERBOSE=1` to see godog's step output and snippets for undefined steps. Return `godog.ErrPending` when a step depends on work that has not landed.

End-to-end: `make e2e` replays every fixture under `e2e/fixtures` through a real `agentmarkd`, the docker sandbox and the CLI (join, start, submit) with the judge replayed from the recording, and fails if a score drifts by more than 0.1. `make e2e-check` verifies the fixture manifests, golden trajectories and the personal-data scan without docker. `make e2e-record TASK=<id>` records a fresh fixture with `claude` and the real judge (needs `ANTHROPIC_API_KEY_FILE`). Architecture §18 has the format.

## Sandboxed agents and git

Agent sandboxes can leave a zero-byte, read-only `.git/config.lock` behind when a git command that writes config (`git push -u`, `git branch --set-upstream-to`, `git remote add`) is denied mid-write. Every later config write then fails with `could not lock config file`. Run git commands that write `.git/config` outside the sandbox. If the lock already exists, check that no git process is running, delete it, and retry.

## Before opening a PR

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
make acceptance-docker
docker build -t agentmark:local .
```

All must pass. CI runs the same plus the hello-api fail→pass check and the single-task-folder check.
