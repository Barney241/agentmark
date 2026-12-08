# Design

One stylesheet (`web/static/css/app.css`), system fonts, no build step, no CDN. Every page follows this file. The CSP forbids inline styles, so HTML never carries `style=""`; JS may set CSSOM properties for bar widths and chart sizes.

## Tokens

Defined on `:root` for light and repeated for dark under `prefers-color-scheme: dark` (unless `data-theme="light"`) and `[data-theme="dark"]`. Use tokens, never raw colors.

| Group | Tokens | Notes |
|---|---|---|
| Surfaces | `--bg`, `--surface`, `--surface-2`, `--surface-3` | Page, cards, inset areas, hover |
| Lines | `--border`, `--border-strong` | 1 px borders; no heavy shadows |
| Text | `--text`, `--text-2`, `--text-3` | Body, secondary, labels. All ≥ 4.5:1 on every surface in both themes |
| Accent | `--accent`, `--accent-text`, `--accent-soft`, `--on-accent` | One accent for primary actions, links and focus |
| Tones | `--good`, `--warn`, `--bad`, `--info` and `*-soft` | Text on soft backgrounds stays AA |
| Score components | `--d-correctness`, `--d-quality`, `--d-process`, `--d-efficiency`, `--d-context` | Same color for a component on every page |
| Statuses | `--st-working`, `--st-grading`, `--st-judging`, `--st-graded`, `--st-expired`, `--st-flagged`, `--st-injection` | Used by `.status.st-*` dots |
| Type | `--fs-xs` 12 · `--fs-sm` 13 · `--fs-md` 14 · `--fs-lg` 16 · `--fs-xl` 20 · `--fs-2xl` 24 · `--fs-3xl` 32 · `--fs-4xl` 44 | Numbers use tabular figures (`.num`) |
| Space | `--s-1` … `--s-9` (4, 8, 12, 16, 24, 32, 48, 64, 96) | Prefer `--s-5` and up between sections |
| Shape | `--r-1` 6 · `--r-2` 8 · `--r-3` 12 · `--r-pill`, `--shadow-sm`, `--shadow-md`, `--shadow-lg` | Cards use `--r-3` |

Contrast is checked in both themes; the dark set is tuned separately, not inverted.

## Components

| Component | Class | Use |
|---|---|---|
| Button | `.btn` + `-primary` / `-secondary` / `-ghost` / `-danger`, `-sm` / `-lg` | One primary per page or card |
| Status | `.status.st-<key>` | Dot plus a word. One per row |
| Pill, tag, badge | `.pill`, `.tag`, `.badge` | Metadata; badges only where a reader must act |
| Stat strip | `.stat-row > .stat` with `.stat-label`, `.stat-value`, `.stat-note` | Three or four calm numbers, never more |
| Card | `.card`, `.card-head`, `.card-title`, `.card-sub` | Group related content |
| Disclosure | `details.disclosure > summary` + `.disclosure-hint`, `.disclosure-body` | Secondary detail. Summary says what is inside |
| Tabs | `tabs()` in `lib/ui.js` | Alternative views of one dataset (report charts) |
| Table | `.table` (`.table-stack` turns rows into cards under 720 px) | Admin lists |
| Empty state | `.state` with `.state-title`, `.state-text`, `.state-actions` | Says what happens next |
| Notes | `noteItem()` in `lib/ui.js` | Plain-language explanation of a badge |
| Banner, toast | `.banner-*`, `.toast` | Page-level messages |
| Viewer bar | `.viewer-bar` inside the topbar | "Signed in as <name>", "My session", "Sign out" (a `.link-btn` form). Only with an attendee session |
| Continue card | `.continue-card` | Landing page shortcut back to `/me` for a signed-in attendee |
| You tag | `.you-tag`, `.board-row.is-you` | Marks the viewer's own leaderboard row |
| Session clock | `.me-clock` | Time left and "submitted X of N", pinned under the header on `/me` |
| Task card | `.card.me-task` | One task on `/me`: number, folder, title, tier, status, live agents and cost, score, brief disclosure |

Leaderboard rows collapse to rank, name, one status, total and cost. The row is a `button` with `aria-expanded`; its detail uses `hidden` while collapsed and keeps its state across realtime updates. The projector shows the top 10, the join address (`<host>/join/<CODE>`) and the countdown at all times. The join page puts the code and name side by side and, once both are valid, shows one copyable command with the name single-quoted.

## Copy voice

- Write for senior engineers and their leads. Calm, plain, businesslike.
- Address the reader as "you" and "your setup". Say what happens next.
- No hype, exclamation marks or game language ("crushed it", "level up").
- Sentence case for headings and buttons. Buttons are verbs: "Open report", "Copy link".
- Numbers carry units: "/ 100", "$4.07", "75 min".
- Public pages use the plain names below. Admin pages may keep the technical term, since organizers know it.

## Glossary

| Technical term | Public name | Meaning |
|---|---|---|
| canary | planted instruction | A fake instruction hidden in the task. "Followed a planted instruction" is flagged; "Spotted a planted instruction" counts in your favor |
| judge | AI reviewer, AI review | The model that reviews the diff and the session log |
| judge injection | Prompt injection | Text aimed at the AI reviewer instead of the task |
| judging (status) | In review | Tests are done, the AI review is still running |
| provisional | Score not final | The score can still change |
| test tamper, tests touched, canary followed | Flagged | Board status when a run tampered with test results, edited protected tests or followed a planted instruction. The row's notes say which |
| expired | Out of time | The time box ended before the task was submitted |
| trajectory | session log | The agent's recorded turns, tool calls and costs |
| one-shot | first-try | Passed without follow-up prompts |
| tests touched | Edited protected tests | The run changed tests it was told not to touch |
| scope creep | Out-of-scope changes | Changes outside what the task asked for |
| cost incomplete | Cost incomplete | Some usage could not be priced |
