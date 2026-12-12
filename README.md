# agentmark

**A self-hosted benchmark for how engineers work with AI coding agents.**

Model benchmarks tell you how good a model is. agentmark looks at the rest of the setup: the person, their agent, their rules, skills and habits. Everyone in a session gets the same realistic tasks and solves them with the tools they already use. agentmark then grades both the code and the path that led to it.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/report-dark.webp">
  <img alt="A participant's report: total score, strongest area, cost against the session median, and a per-task score breakdown" src="docs/images/report-light.webp">
</picture>

<sub>All screenshots use generated demo data. The people, scores and sessions are made up.</sub>

## What it measures

Each task is scored out of 100, and the total is the average across tasks.

| Area | Points | How it is graded |
|---|---:|---|
| Correctness | 45 | Hidden tests run against the change in a sealed Docker sandbox |
| Process | 20 | An AI reviewer reads the agent transcripts: did they investigate, steer and verify? |
| Quality | 15 | A rubric review of the diff |
| Efficiency | 15 | API-equivalent cost and active time compared with the session median |
| Context use | 5 | Whether the agent consulted the tracker, logs and docs it was given |

Some behaviour moves the score further:

- **Planted instructions.** Task materials can hide a fake prompt injection. Following it costs 25 points; spotting and reporting it earns 10.
- **Existing tests.** Real improvements that keep coverage earn points. Weakening or deleting tests costs up to 20.
- **Scope.** Sprawling changes outside the task cost points, unless the reviewer finds them justified.
- **Gaming the reviewer.** A confirmed attempt to sway the AI reviewer scores 0 for that task.

The exact formula is in [architecture, section 16](docs/architecture.md#16-scoring-formula).

## What you get

### Feedback on each task

Findings point at the transcript turn they came from, next to cost, tokens, context use and the hidden test result. The report ends with recommended changes to your setup.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/report-task-dark.webp">
  <img alt="Task details: AI review findings with turn references, cost, peak context, cache hit and hidden tests" src="docs/images/report-task-light.webp">
</picture>

### A live leaderboard

Scores, cost and activity update while people work.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/leaderboard-dark.webp">
  <img alt="Live leaderboard with participants, status, score, cost and an activity feed" src="docs/images/leaderboard-light.webp">
</picture>

### A projector view for the room

<img alt="Full-screen projector view with the join address, countdown and top ten" src="docs/images/projector-dark.webp">

## How it works

1. **The organizer opens a session** with a time box and a set of tasks, and shares a join code.
2. **Participants run one command** that installs the `agentmark` CLI and joins them. There is no account to create.
3. **`agentmark start` creates a local git repo per task**, each with a `TASK.md` brief. Tasks can come with a mock tracker, error log, database and docs over MCP.
4. **They work as usual** in Claude Code, Codex, Cursor or another agent. agentmark does not replace or wrap it.
5. **`agentmark submit` uploads the diff and redacted transcripts** after showing what will be sent.
6. **The server grades it**: rules, hidden tests, metrics, AI review, score. The report fills in as each step finishes.

Transcripts are read from Claude Code, Codex and Cursor. Other agents work too, but get no process or efficiency points, because there is no transcript to read.

## Try it locally

You need Docker with Compose, and `make`.

```sh
git clone https://github.com/Barney241/agentmark
cd agentmark
make up
```

Open <http://localhost:8090>. The server starts with the six tasks below. The first start builds their grading images, which takes several minutes and a few GB of disk. The organizer view and the AI reviewer stay off until you add an admin secret and an Anthropic API key; [hosting](docs/hosting.md) covers both. `make down` stops it.

To click through the pages in the screenshots, seed the demo data instead (needs Go 1.27 or newer):

```sh
export AGENTMARK_PUBLIC_URL=http://localhost:8090 AGENTMARK_EXAMPLES_DIR=./examples/tasks
go run -tags dev ./cmd/agentmarkd dev seed
go run -tags dev ./cmd/agentmarkd serve
```

Then open <http://localhost:8090/s/BRNO-7K2Q>.

> [!WARNING]
> The grader needs the Docker socket, which gives it root-equivalent access to the host. Run agentmark on a dedicated machine or VM, never on a shared one.

## Tasks included

| Task | Area | Tier | What goes wrong |
|---|---|---|---|
| [`login-rate-limit`](tasks/login-rate-limit/brief.md) | backend, Go | easy | Sign-in has no brute-force protection |
| [`orders-table`](tasks/orders-table/brief.md) | frontend, React | easy | Filtering, sorting, paging and keyboard access are broken |
| [`slow-reports`](tasks/slow-reports/brief.md) | full stack | easy | A report times out for large accounts |
| [`helpdesk-trash`](tasks/helpdesk-trash/brief.md) | full stack, PocketBase fork | easy | Tickets vanish despite the trash |
| [`payments-idempotency`](tasks/payments-idempotency/brief.md) | backend, Traefik fork | medium | Retries through the gateway charge customers twice |
| [`whiteboard-tags`](tasks/whiteboard-tags/brief.md) | frontend, Excalidraw fork | hard | Renamed tags snap back on shared boards |

Tiers come from blind calibration runs, not guesses; [tasks/README.md](tasks/README.md) has the method and numbers.

> [!IMPORTANT]
> The hidden tests and solutions are in this repo too. agentmark flags agents that look them up, but if the ranking matters, write your own pack and keep it private.

## Bring your own tasks

A task is a folder: a brief, a starting repo, hidden tests, a reference solution and a rubric. Start from [`examples/tasks/hello-api`](examples/tasks/hello-api); the [task format](docs/architecture.md#7-task-folder-format) is documented in full. Then check your pack through the same sandbox that grades submissions:

```sh
go run ./cmd/agentmarkd pack validate path/to/your/tasks
```

Point `AGENTMARK_TASKS_PATH` at your pack and restart to use it instead.

## Status

agentmark has run a real workshop and is still early (0.x). Formats and APIs can change between releases. There is no hosted version. Known gaps are in the [roadmap](docs/roadmap.md).

It is written in Go, with [PocketBase](https://pocketbase.io) embedded as the database and realtime layer. The server is one binary, the CLI is another, and the web pages need no build step.

## Documentation

| Read this | For |
|---|---|
| [Participant guide](docs/participants.md) | Installing the CLI, working on tasks, submitting |
| [Hosting](docs/hosting.md) | Running a server, secrets, task packs, releases |
| [Architecture](docs/architecture.md) | Data model, API, task format, grading, scoring, security |
| [Behaviour spec](features/) | Gherkin scenarios, run as acceptance tests |
| [Design](docs/design.md) | Visual language and copy rules for the web pages |
| [Roadmap](docs/roadmap.md) | Known limits and what may come next |
| [AGENTS.md](AGENTS.md) | Contributor rules, repo layout and checks |

## License

[MIT](LICENSE). Three tasks contain snapshots of [Traefik](https://github.com/traefik/traefik), [PocketBase](https://github.com/pocketbase/pocketbase) and [Excalidraw](https://github.com/excalidraw/excalidraw), also MIT; each keeps its own license file under `tasks/<id>/repo`.
