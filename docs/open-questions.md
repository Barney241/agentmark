# Open questions

Each item states the question, what the spec assumes today, and the recommendation. Items marked **(product)** need the owner's call; the rest are engineering defaults that can change without touching the spec's shape.

1. ~~**Hidden tests and solutions are in a public repo.**~~ **Resolved (user):** real tasks live in the private repo `Barney241/agentmark-tasks` (content only: tasks at its root plus CI that runs `agentmarkd pack validate`, see #26), mounted read-only via `AGENTMARK_TASKS_DIR`; the public repo ships only `examples/tasks/hello-api`. The `solution_lookup` rule stays as a tripwire. The image never `COPY`s the private pack (CI check). See architecture §2, §7, §20.

2. **How a participant proves a roster identity. (product)** Spec today: session join code + roster email, first claim wins, admin can reset. Weak against someone typing a colleague's email first. **Recommend:** keep for MVP now that admin reset gives the real owner a fresh run (`status = reset`, architecture §4); add an optional per-row PIN column in the roster CSV later.

3. **Where understanding answers score.** Spec today: 5 of the 20 process points (two answers × 0–2 × 1.25), graded inside the quality judge call against the diff, two generic questions. **Recommend:** keep; add optional `questions.toml` per task later for sharper questions.

4. **Same tasks for everyone vs per participant.** Spec today: everyone in a session gets the same tasks, which makes session medians meaningful; `per_participant` is cut from MVP. **Recommend:** defer per-participant assignment until public mode needs it.

5. **Withheld or deleted transcripts.** A participant could hide transcripts to look cheap. Spec today: the CLI hashes added lines per edit before truncation; provenance < 50% raises an admin-review finding with no automatic penalty; only a task with no matched transcript at all gets process and efficiency 0. **Recommend:** keep; tune the threshold on T8 trial data; do not require `watch`.

6. **Multi-task transcripts.** One agent session in the parent dir working on several tasks. Spec today: attribute by cwd then file paths, split shared tokens evenly. Shared events are copied into each task's trajectory with `shared: true` (no `shared_events_ref`). **Recommend:** keep; tell participants in the onboarding text to start one agent per task dir.

7. **Upload normalized trajectories only.** Spec today: the CLI uploads normalized, redacted events, not raw files, so the server cannot re-parse after a parser fix. **Recommend:** keep (privacy, size); no re-upload path: a parser fix applies to future submissions.

8. **Cursor transcripts.** Format unverified, usage likely absent. Spec today: best-effort parse; unpriced agents are excluded from cost, and any task with an unpriced agent gets the neutral `cost_pts = 5` plus flag `cost_incomplete`, with no rescale of other components. **Recommend:** keep; verify the format on a real machine before the first workshop.

9. **Time for efficiency = active time, not start-to-submit.** All tasks start together, so wall time punishes whichever task is submitted last. Spec today: `time_pts` uses task active time (union of agent activity); wall time is shown. This deviates from the brief's wall-time wording; the lead accepted it. **Recommend:** keep.

10. **Brute-force signals have no direct point penalty.** Cost points already price brute force; signals are findings and judge input. **Recommend:** keep for MVP; revisit with workshop data.

11. **Interrupt grading.** T8 hidden tests do not cover `interrupt.md`. Spec today: the quality judge returns `interrupt_handled`, which is shown in the report and **not scored**; latency is in multitasking. **Recommend:** later add optional `hidden_interrupt/` tests run only when an interrupt was delivered.

12. **Multitasking is report-only.** Spec today: overlap, idle gaps, interrupt latency are shown, not scored. **Recommend:** keep until there is data to weight it.

13. ~~**Price source.**~~ **Resolved (T2):** `go run ./internal/cost/genprices` builds `internal/cost/prices.json` from LiteLLM's `model_prices_and_context_window.json` (MIT) plus `internal/cost/price_overrides.json`, records `source_ref` per row and fails when a required model (Claude 5 family, current GPT/Codex) is missing. See architecture §12.

14. ~~**Fast-mode pricing.**~~ **Resolved (T2):** `fast_multiplier` defaults to 1; the overrides file sets 2 for Opus 5.5, Opus 5, Fable 5.2 and Mythos 5.2 per Anthropic's pricing page. Codex has no fast flag.

15. ~~**Claude effort level is not in transcripts.**~~ **Resolved (T2):** current Claude Code assistant lines carry a top-level `effort`, and subagent `meta.json` may too; the parser keeps the highest effort seen per agent, alongside Codex `turn_context.effort`.

16. ~~**Codex compaction marker.**~~ **Resolved (T2):** the top-level `compacted` line marks a compaction; a leading `response_item` of type `compaction` is inherited history and `event_msg` `context_compacted` is a duplicate. See architecture §10.

17. **No-build static frontend.** Spec today: HTML + ES modules + vendored PocketBase SDK + hand-written SVG charts, no SPA build. **Recommend:** keep; admin pages may share one small ES module, still no build step.

18. **Deadline grace.** Spec today: 120 s after the deadline for uploads to arrive; the `expire` job runs at deadline + 120 s, never earlier. **Recommend:** keep; the CLI warns at T−5 min.

19. **Efficiency changes after a participant's submit.** Medians move as peers finish, so scores shift until close. **Recommend:** keep (honest), mark provisional, freeze at close.

20. **Judge failure.** Spec today: stage `failed`, provisional scores, admin rejudge. **Recommend:** keep; alert on the admin monitor.

21. **Retention of aggregates.** Spec today: scores and board rows stay after the 30-day purge; `results.judge` raw JSON is purged with transcripts because it can quote them. **Recommend:** keep for calibration stats; delete-my-data removes them too.

22. **Docker socket in public mode. (product, later)** Root-equivalent. **Recommend:** workshop-only as documented; public mode needs a separate grading host or a gVisor/rootless runtime before launch.

23. **Admin is one shared secret.** Audit "who" is a self-declared name per login. **Recommend:** enough for a workshop; move to PocketBase superusers or GitHub OAuth admins when there is more than one organizer.

24. **Score override vs public trust.** Spec today: overrides show "adjusted" publicly without the reason. Reports are public by slug, so the reason stays admin-only. **Recommend:** keep; the organizer tells the participant directly.

25. **`n_tasks` range.** The brief says 3–5 tasks per session. Spec today: `n_tasks` 1–5, because e2e and demos use 1–2; the admin form defaults to 3. **Recommend:** keep 1–5; workshops use 3–5.

26. **`taskpack` is public, not `internal/`.** The private `agentmark-tasks` CI must reuse the format, scorer and validator, and Go forbids importing another module's `internal/` packages. Spec today: public package `taskpack/` plus `agentmarkd pack validate|calibrate`, so the private repo holds content and CI only. **Recommend:** keep.

27. **Warm Go build cache for big tasks. (later)** Spec today: every grading run starts with an empty `GOCACHE` on the `/tmp` tmpfs, so a large Go task (traefik-sized) spends about 230 s compiling on 1 CPU and needs `[sandbox]` raised to fit the cache. **Recommend:** bake a warm `GOCACHE` into the task image (built from repo/ plus hidden/ at image build) and copy it into a per-run volume at container start, cutting the compile to seconds and letting those tasks drop back toward the default limits.

28. **Release signing. (later)** Spec today: `install.sh` checks SHA-256 against `checksums.txt` from the same release, which catches corrupt or truncated downloads but not a compromised release. **Recommend:** sign `checksums.txt` and the image with cosign keyless signing from the release workflow (goreleaser `signs`/`docker_signs`), and verify in `install.sh` when `cosign` is present.

29. **Same uid for harness and submission code.** Spec today: the test harness and the submitted code run as one sandbox uid, so submission code can write to its own runner's output file while that runner runs. Earlier runners' output is captured and deleted before the next runner starts, a forged pass next to the real report counts as a duplicate and fails the case, and `harness_access` evidence goes to the judge only. **Recommend:** accept for the MVP; later run the harness under a separate uid, or read results from outside the container after the run, so submission code cannot reach them at all. See architecture §13, §19.

30. **A process-call outage re-pays the quality call.** Spec today: the judge job runs quality then process; when process fails on an outage, the job is retried as a whole, so quality is called again (the cached task prefix keeps the extra cost small). The lead accepted it. **Recommend:** keep for MVP; if outages turn out common, store the quality verdict on its first success and skip it on the recheck.
