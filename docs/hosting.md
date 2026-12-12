# Hosting

How to run an agentmark server for a workshop.

> [!WARNING]
> agentmarkd grades submissions in Docker containers, so it needs `/var/run/docker.sock`. That is root-equivalent access to the host. Use a dedicated VM and stop the server when no session is running.

## Start with Compose

```sh
make up
curl -fsS http://localhost:8090/api/health
make down
```

`make up` sets `DOCKER_GID` to the group of `/var/run/docker.sock` and runs `docker compose up -d --wait`. Plain `docker compose up -d` works too, but assumes gid 999. With the wrong gid the server still starts and logs `grading disabled: no docker`; with the right one it logs `docker reachable`.

Released images are at `ghcr.io/barney241/agentmark` for linux/amd64 and linux/arm64. To use one instead of building, set `AGENTMARK_IMAGE=ghcr.io/barney241/agentmark:<version>` and run `docker compose pull` before `make up`.

## Turn on the organizer view and the AI reviewer

Both are off on a fresh clone and say so in the logs. Add two files to `secrets/` (gitignored):

| File | Turns on |
|---|---|
| `admin_secret` | The organizer view at `/admin` (16 characters or more) |
| `anthropic_api_key` | The AI reviewer: quality and process points, findings and setup feedback |

The exact commands are in [secrets/README.md](../secrets/README.md).

## Settings

| Variable | Use |
|---|---|
| `AGENTMARK_PUBLIC_URL` | The address participants use. Join commands and report links are built from it |
| `AGENTMARK_PORT` | Host port, default 8090 |
| `AGENTMARK_TASKS_PATH` | Your task pack on the host, default `./tasks` |
| `AGENTMARK_TRUSTED_PROXY_HEADERS` | The header that carries the client IP when you run behind a proxy |
| `AGENTMARK_PB_ADMIN_UI` | Set to `off` to remove PocketBase's own admin UI at `/_/` |

Put the server behind a reverse proxy with HTTPS. Until a PocketBase superuser exists, the logs contain a one-time installer link; create one with `docker compose exec agentmarkd agentmarkd superuser upsert <email> <password> --dir /pb_data`, or turn the UI off.

## Tasks

Compose mounts the six tasks in [`tasks/`](../tasks/README.md). Their grading images are built on first start, which takes several minutes and a few GB of disk.

Hidden tests and solutions for those tasks are public. agentmark flags agents that look them up, but for a session where the ranking matters, write your own pack and keep it private:

1. Write tasks in the [task format](architecture.md#7-task-folder-format), starting from [`examples/tasks/hello-api`](../examples/tasks/hello-api).
2. Check them: `go run ./cmd/agentmarkd pack validate <dir>`. The hidden tests must fail on the starting repo and pass with your reference solution.
3. Point `AGENTMARK_TASKS_PATH` at the folder and restart. After later changes, use sync on the organizer's task registry page.

If Compose ran before your folder existed, Docker created it empty and owned by root on Linux. `rmdir` it first. An empty pack loads only the example `hello-api`.

## Run without Compose

```sh
make build
AGENTMARK_PUBLIC_URL=http://localhost:8090 \
AGENTMARK_TASKS_DIR=./tasks \
AGENTMARK_EXAMPLES_DIR=./examples/tasks \
./bin/agentmarkd serve
```

If neither task directory exists, the server refuses to start rather than deactivating tasks.

## Data

Everything lives in the `pb_data` volume: the database, uploaded diffs and redacted transcripts. Back it up with the server stopped. Submission data is purged after the session's retention period (30 days by default); scores stay.

## Releases

Pushing a `v*` tag runs `.github/workflows/release.yml`. goreleaser publishes the CLI and server archives with `checksums.txt` to GitHub Releases, and the server image goes to `ghcr.io/barney241/agentmark`. For a local dry run use `goreleaser release --snapshot --clean`.
