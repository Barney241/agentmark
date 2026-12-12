# Participant guide

For people joining an agentmark session. Your organizer gives you a server URL and a join code.

## What you need

- `git`, and a macOS or Linux terminal. Windows works through WSL or the release binary.
- The tools your session's tasks use. Unless the organizer says otherwise that is Go 1.27 or newer, Node.js 22.13 or newer and Corepack (`corepack enable`). The join page lists the exact set for your session with install steps.
- The coding agent you normally use. agentmark reads session logs from Claude Code, Codex and Cursor. Other agents work too, but get no process or efficiency points.

After installing, `agentmark doctor` checks every tool and says how to fix what is missing.

## Join

Open `https://<server>/join/<JOIN-CODE>`, type your name and copy the command it shows. Or run it yourself:

```sh
curl -fsSL https://<server>/install.sh | sh -s <JOIN-CODE> 'Your Name'
```

The script picks the archive for your OS and CPU (Linux or macOS, amd64 or arm64) from [GitHub Releases](https://github.com/Barney241/agentmark/releases), checks its SHA-256 against `checksums.txt`, installs to `~/.local/bin` (or `$AGENTMARK_BIN_DIR`) and joins you under the name shown on the leaderboard.

- Leave the name out and `agentmark join` asks for it.
- If the organizer loaded a roster of emails, you can type your roster email instead.
- If someone already uses your name, add your surname initial.
- If the install directory is not on your `PATH`, the script prints the line to add.

## Work on the tasks

1. **Get your tools ready:** run `agentmark doctor` and fix what it lists.
2. **Wait for the organizer to say go**, then run `agentmark start`. It downloads your tasks into a new folder, `agentmark-<CODE>`, with one folder per task, runs their setup and prints what to do (also saved as `START_HERE.md`). `--dir <folder>` puts it elsewhere.
3. **Work on one task at a time.** Each task folder is its own local git repo with a `TASK.md` brief. Open your agent there and work as in any repo. There is no remote, so there is nothing to push; committing is optional. Stay on the branch you were given. If the task mentions tickets, incidents, a database or internal docs, run `agentmark mcp` in the task folder to get the config for Claude Code, Codex or Cursor.
4. **Submit:** run `agentmark submit` in the task folder. It asks two short questions, and each task is submitted once.
5. **Check progress:** `agentmark status` shows what is left, the time and the next step.
6. **See your result:** the report link from `start` and `submit` fills in as tasks are graded.

## What gets uploaded

`agentmark submit` sends your changes since the task started, committed or not, your two answers, and the agent session logs for that task. Gitignored files, `TASK.md` and `.agentmark/` are not uploaded.

Logs from Claude Code and Codex (any `~/.claude*` or `~/.codex*` profile) and Cursor are found automatically; `--transcripts <dir>` covers other locations. Secrets and personal paths are redacted on your machine before upload and again on the server. You see a preview and confirm before anything is sent.

Public reports show the AI reviewer's findings, never your transcripts. `agentmark delete` removes your data from the session.

## Your session in the browser

After you join, the join page signs that browser in by itself and opens your session page, `/me`, with your tasks, time left, scores and report links.

- **Another browser:** `agentmark open` opens a one-time sign-in link. `agentmark open --print` shows the link instead; it is valid once, for 10 minutes.
- **Sign out:** use "Sign out" in the header, or `agentmark signout --all` to end every browser session. When the terminal signs a browser in, it says which one ("opened 10:42, Firefox on Linux"). If that was not yours, sign out everywhere.

## Other ways to install

After any of these, run `agentmark join --server https://<server> --name 'Your Name' <JOIN-CODE>`.

- **Nix** (flakes): `nix shell github:Barney241/agentmark` puts `agentmark` on your `PATH`. To run it once: `nix run github:Barney241/agentmark -- join --server https://<server> <JOIN-CODE>`.
- **Go** (1.27 or newer): `go install github.com/Barney241/agentmark/cmd/agentmark@latest`.
- **Release binary:** download `agentmark_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) from [GitHub Releases](https://github.com/Barney241/agentmark/releases), check it against `checksums.txt`, unpack it and put `agentmark` on your `PATH`.

If the server needs a newer CLI, every command says so; rerun the install line.
