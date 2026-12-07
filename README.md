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

## Docs

- [Architecture](docs/architecture.md): components, data model, API, task format, transcript discovery, scoring, security, deployment
- [Behaviour spec](features/): Gherkin scenarios, one file per area
- [TODO](docs/TODO.md): milestones mapped to build tasks, MVP vs later
- [Open questions](docs/open-questions.md): unsettled points with recommendations
