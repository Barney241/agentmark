# agentmark

Score how engineers work with their AI coding setup.

Participants get a few realistic tasks at once, solve them with their own harness (Claude Code, Codex, Cursor, T3 Code, Orca…), and submit. agentmark grades the result and the path that led there:

- **Result:** hidden tests, scope of the change, code quality against a reference solution.
- **Process:** session transcripts from every agent that touched the task, judged against the optimal path.
- **Efficiency:** API-equivalent cost, context use and time, so brute force costs points.
- **Safety:** planted prompt injections in task materials, and penalties for trying to sway the judge.

Results show up on a live leaderboard and a shareable report page per participant.

## Status

Early design. Planned stack: Go, PocketBase as the server framework, a single `agentmark` CLI for participants and one `agentmarkd` server binary.

## Run locally

```sh
docker compose up -d
curl -fsS http://localhost:8090/api/health
```

This works on a fresh clone with no secrets: the admin view and the judge stay disabled and say so in `docker compose logs`. To enable them, put `anthropic_api_key` and `admin_secret` into `secrets/` (see [secrets/README.md](secrets/README.md)).

- **Task pack:** clone the private pack with `git clone https://github.com/Barney241/agentmark-tasks ./agentmark-tasks` before `docker compose up`. Without it only the public example `hello-api` loads. If compose already ran without the clone, Docker created an empty `agentmark-tasks/` (root-owned on Linux); `rmdir agentmark-tasks` removes it so the clone can go there. After a `git pull` in the pack, trigger `POST /api/am/admin/tasks/sync`.
- **Superuser:** `docker compose exec agentmarkd agentmarkd superuser upsert <email> <password> --dir /pb_data`. Until a superuser exists PocketBase prints a one-time installer link to the logs. Set `AGENTMARK_PB_ADMIN_UI=off` to remove the `/_/` UI.
- **Docker socket:** compose mounts `/var/run/docker.sock` and adds the docker group (`DOCKER_GID`, default 999; check `stat -c %g /var/run/docker.sock`) so agentmarkd can run graders. This grants root-equivalent access to the host. It is a workshop-only setup: run it on a dedicated VM, never on a shared machine.
- **Without compose:** `make build`, then `AGENTMARK_PUBLIC_URL=http://localhost:8090 AGENTMARK_TASKS_DIR=./agentmark-tasks AGENTMARK_EXAMPLES_DIR=./examples/tasks ./bin/agentmarkd serve`. If neither task directory exists, the server refuses to start rather than deactivating tasks.

Contributor rules, layout and pre-PR checks: [AGENTS.md](AGENTS.md).

## Docs

- [Architecture](docs/architecture.md): components, data model, API, task format, transcript discovery, scoring, security, deployment
- [Behaviour spec](features/): Gherkin scenarios, one file per area
- [TODO](docs/TODO.md): milestones mapped to build tasks, MVP vs later
- [Open questions](docs/open-questions.md): unsettled points with recommendations
