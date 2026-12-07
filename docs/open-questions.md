# Open questions

Each item states the question, what the spec assumes today, and the recommendation. Items marked **(product)** need the owner's call; the rest are engineering defaults that can change without touching the spec's shape.

1. **Hidden tests and solutions are in a public repo. (product)** `tasks/<id>/hidden`, `solution.patch`, `optimal.md` and `rubric.md` are readable on GitHub, so an agent can look them up. Spec today: `solution_lookup` rule flags it for admin review. **Recommend:** keep a few sample tasks public; ship workshop tasks as a private task pack mounted via `AGENTMARK_TASKS_DIR`; keep the lookup rule.

2. **How a participant proves a roster identity. (product)** Spec today: session join code + roster email, first claim wins, admin can reset. Weak against someone typing a colleague's email first. **Recommend:** keep for MVP (in-room workshop, admin sees claims live); add an optional per-row PIN column in the roster CSV later.

3. **Where understanding answers score.** Spec today: inside process (5 of 20 points: two answers × 0–2 × 1.25), two generic questions. **Recommend:** keep; add optional `questions.toml` per task later for sharper questions.

4. **Same tasks for everyone vs per participant.** Spec today: `assignment_mode` with default `same`, which makes session medians meaningful. **Recommend:** keep `same` as default.

5. **Withheld or deleted transcripts.** A participant could hide transcripts to look cheap. Spec today: provenance < 50% zeroes process and efficiency. **Recommend:** keep; tune the threshold on T8 trial data; consider requiring `watch` for ranked public sessions.

6. **Multi-task transcripts.** One agent session in the parent dir working on several tasks. Spec today: attribute by cwd then file paths, split shared tokens evenly. **Recommend:** keep; tell participants in the onboarding text to start one agent per task dir.

7. **Upload normalized trajectories only.** Spec today: the CLI uploads normalized, redacted events, not raw files, so the server cannot re-parse after a parser fix. **Recommend:** keep (privacy, size); bump `parser_version` and ask for re-upload only in the rare case a fix matters.

8. **Cursor transcripts.** Format unverified, usage likely absent. Spec today: best-effort parse, agents `unpriced` and excluded from cost with a visible note. That favours Cursor users on cost. **Recommend:** verify on a real machine before the first workshop; if no usage exists, exclude Cursor-only tasks from cost ranking (efficiency cost part → time only, scaled to 15).

9. **Time for efficiency = active time, not start-to-submit.** All tasks start together, so wall time punishes whichever task is submitted last. Spec today: `time_pts` uses task active time (union of agent activity); wall time is shown. **Recommend:** keep.

10. **Brute-force signals have no direct point penalty.** Cost points already price brute force; signals are findings and judge input. **Recommend:** keep for MVP; revisit with workshop data.

11. **Interrupt grading.** T8 hidden tests do not cover `interrupt.md`. Spec today: judge returns `interrupt_handled` (shown, feeds quality), latency in multitasking. **Recommend:** later add optional `hidden_interrupt/` tests run only when an interrupt was delivered.

12. **Multitasking is report-only.** Spec today: overlap, idle gaps, interrupt latency are shown, not scored. **Recommend:** keep until there is data to weight it.

13. **Price source.** Spec today: vendored snapshot `internal/cost/prices.json` refreshed per release and by admin. **Recommend:** generate it from LiteLLM's `model_prices_and_context_window.json` (MIT), mapping fields to our buckets, with a Go test that fails when a model used in fixtures has no price.

14. **Fast-mode pricing.** Spec today: `fast_multiplier` per price row. Codex has no fast flag in transcripts we saw. **Recommend:** keep; verify Claude `speed: "fast"` pricing against the published list when seeding.

15. **Claude effort level is not in transcripts.** Only Codex `turn_context.effort` and Claude subagent `meta.json` hint at it. **Recommend:** `max_effort_tiny_diff` uses what exists; add Claude when a field appears.

16. **Codex compaction marker.** Not confirmed on a real rollout. **Recommend:** T2 verifies on a long Codex session and records the exact type in the parser and §10.

17. **No-build static frontend.** Spec today: HTML + ES modules + vendored PocketBase SDK + hand-written SVG charts, no SPA build. **Recommend:** keep; charts are few and simple. Revisit only if the admin pages outgrow it.

18. **Deadline grace.** Spec today: 120 s after the deadline for uploads to arrive. **Recommend:** keep; the CLI warns at T−5 min.

19. **Efficiency changes after a participant's submit.** Medians move as peers finish, so scores shift until close. **Recommend:** keep (honest), mark provisional, freeze at close.

20. **Judge failure.** Spec today: stage `failed`, provisional scores, admin rejudge. **Recommend:** keep; alert on the admin monitor.

21. **Retention of aggregates.** Spec today: scores and board rows stay after the 30-day purge. **Recommend:** keep for calibration stats; delete-my-data removes them too.

22. **Docker socket in public mode. (product, later)** Root-equivalent. **Recommend:** workshop-only as documented; public mode needs a separate grading host or a gVisor/rootless runtime before launch.

23. **Admin is one shared secret.** Audit "who" is a self-declared name per login. **Recommend:** enough for a workshop; move to PocketBase superusers or GitHub OAuth admins when there is more than one organizer.

24. **Score override vs public trust.** Spec today: overrides show "adjusted" publicly without the reason. Reports are public by slug, so the reason stays admin-only. **Recommend:** keep; the organizer tells the participant directly.
