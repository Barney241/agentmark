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
make up
curl -fsS http://localhost:8090/api/health
make down
```

`make up` sets `DOCKER_GID` to the group of `/var/run/docker.sock` and runs `docker compose up -d --wait`. The raw equivalent is `DOCKER_GID=$(stat -c %g /var/run/docker.sock) docker compose up -d --wait`. Plain `docker compose up -d` also works but assumes gid 999. If the gid is wrong the server still starts and logs `grading disabled: no docker`; the right gid logs `docker reachable`.

This works on a fresh clone with no secrets: the admin view and the judge stay disabled and say so in `docker compose logs`. To enable them, put `anthropic_api_key` and `admin_secret` into `secrets/` (see [secrets/README.md](secrets/README.md)).

- **Task pack:** clone the private pack with `git clone https://github.com/Barney241/agentmark-tasks ./agentmark-tasks` before `docker compose up`. Without it only the public example `hello-api` loads. If compose already ran without the clone, Docker created an empty `agentmark-tasks/` (root-owned on Linux); `rmdir agentmark-tasks` removes it so the clone can go there. After a `git pull` in the pack, trigger `POST /api/am/admin/tasks/sync`.
- **Superuser:** `docker compose exec agentmarkd agentmarkd superuser upsert <email> <password> --dir /pb_data`. Until a superuser exists PocketBase prints a one-time installer link to the logs. Set `AGENTMARK_PB_ADMIN_UI=off` to remove the `/_/` UI.
- **Docker socket:** compose mounts `/var/run/docker.sock` and adds the docker group (`DOCKER_GID`, which `make up` detects; compose defaults to 999) so agentmarkd can run graders. This grants root-equivalent access to the host. It is a workshop-only setup: run it on a dedicated VM, never on a shared machine.
- **Without compose:** `make build`, then `AGENTMARK_PUBLIC_URL=http://localhost:8090 AGENTMARK_TASKS_DIR=./agentmark-tasks AGENTMARK_EXAMPLES_DIR=./examples/tasks ./bin/agentmarkd serve`. If neither task directory exists, the server refuses to start rather than deactivating tasks.

## Install the CLI (participants)

**What you need:** `git`, a macOS or Linux terminal (Windows works through WSL or the release binary), and the tools your session's tasks use. Unless the organizer says otherwise that is Go 1.27 or newer, Node.js 22.13 or newer and Corepack (`corepack enable`); the join page lists the exact set for your session with install steps. Bring the coding agent you normally use: agentmark reads session logs from Claude Code, Codex and Cursor; other agents work too, but get no process score. After installing, `agentmark doctor` checks every tool and says how to fix what is missing.

The organizer gives you a server URL and a join code. The easiest way is to open `https://<server>/join/<JOIN-CODE>`, type your name and copy the command it shows. Or run it yourself: one line installs `agentmark` and joins you under the name shown on the leaderboard:

```sh
curl -fsSL https://<server>/install.sh | sh -s <JOIN-CODE> 'Your Name'
```

The script comes from your agentmark server with its URL and release version baked in. It picks the archive for your OS and CPU (linux or macOS, amd64 or arm64) from [GitHub Releases](https://github.com/Barney241/agentmark/releases), checks its SHA-256 against `checksums.txt`, installs to `~/.local/bin` (or `$AGENTMARK_BIN_DIR`), and runs `agentmark join --name 'Your Name'` with no questions. Leave the name out and `agentmark join` asks for it on the terminal. If the organizer loaded a roster of emails, you can type your roster email there instead. If someone in the session already uses your name, pick another, for example add your surname initial. Without a code, or with no name and no terminal (CI), it prints the join command instead. If the install dir is not on your `PATH`, it prints the `export PATH=…` line to add.

### After you join

1. **Get your tools ready:** run `agentmark doctor` and fix what it lists.
2. **Wait for the organizer to say go**, then run `agentmark start`. It downloads your tasks into a new folder, `agentmark-<CODE>`, one folder per task, runs their setup and prints what to do (also saved as `START_HERE.md` there). `--dir <folder>` puts it elsewhere.
3. **Work on one task at a time:** each task folder is its own local git repo with a `TASK.md` brief. Open your agent in that folder and work as in any repo. There is no remote: nothing to push, no pull request, no merge; committing is optional. Stay on the branch you were given. If the task mentions tickets, incidents, a database or internal docs, `agentmark mcp` in the task folder prints the config for Claude Code, Codex or Cursor.
4. **Submit:** run `agentmark submit` in the task folder. It hands in what is in the folder at that moment, compared with the commit the task started from; committed and uncommitted changes count the same. Gitignored files, `TASK.md` and `.agentmark/` are not uploaded. Session logs from Claude Code and Codex (any `~/.claude*` or `~/.codex*` profile) and Cursor are found automatically; `--transcripts <dir>` covers other locations. Submit asks two short questions, and each task is submitted once.
5. **Check progress:** `agentmark status` shows what is left, the time and the next step.
6. **See your result:** the report link from `start` and `submit` fills in as tasks are graded. `agentmark delete` removes your data.

### Other ways to install

Each of these works on linux and macOS; npx and the release binary also work on Windows x64. Then run `agentmark join --server https://<server> --name 'Your Name' <JOIN-CODE>`; without `--name` it asks for your name on the terminal.

- **Nix** (flakes): `nix run github:Barney241/agentmark -- join --server https://<server> <JOIN-CODE>` runs it once; `nix shell github:Barney241/agentmark` puts `agentmark` on your `PATH`. This builds from source and prints its version as `dev (<commit>)`.
- **npx** (Node.js 18 or newer): `npx @barney241/agentmark join --server https://<server> <JOIN-CODE>`. The package downloads the release binary for your OS and CPU, checks its SHA-256 against `checksums.txt`, caches it per version in your user cache directory, and runs it.
- **Go** (1.27 or newer): `go install github.com/Barney241/agentmark/cmd/agentmark@latest` installs to `$(go env GOPATH)/bin`.
- **Release binary**: download `agentmark_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) from [GitHub Releases](https://github.com/Barney241/agentmark/releases), check it against `checksums.txt`, unpack it and put `agentmark` on your `PATH`. On Windows run `agentmark.exe join --server https://<server> <JOIN-CODE>`.

Working on agentmark itself: `nix develop` gives a shell with Go, make, git and the docker client.

**Your session in the browser.** After you join, the join page signs that browser in by itself and opens your session page. On any other browser run `agentmark open`: it opens a one-time sign-in link (`agentmark open --print` shows the link instead, valid once for 10 minutes). `/me` shows your tasks, time left, scores and report links; "Sign out" in the header ends it. When the terminal signs a browser in, it says which one ("opened 10:42, Firefox on Linux"); if that was not yours, `agentmark signout --all` ends every browser session.

`git` is required for `agentmark start`. If the server needs a newer CLI, every command says so; rerun the install line.

## Releases

Pushing a `v*` tag runs `.github/workflows/release.yml`: goreleaser publishes the CLI and server archives with `checksums.txt` to GitHub Releases, and the server image goes to `ghcr.io/barney241/agentmark` for linux/amd64 and linux/arm64. A local dry run is `goreleaser release --snapshot --clean` (output in `dist/`, gitignored).

Contributor rules, layout and pre-PR checks: [AGENTS.md](AGENTS.md).

## Docs

- [Architecture](docs/architecture.md): components, data model, API, task format, transcript discovery, scoring, security, deployment
- [Behaviour spec](features/): Gherkin scenarios, one file per area
- [TODO](docs/TODO.md): milestones mapped to build tasks, MVP vs later
- [Open questions](docs/open-questions.md): unsettled points with recommendations
