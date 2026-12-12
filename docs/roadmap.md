# Roadmap

agentmark is built for workshops: one organizer, a room of people, a few hours. This page lists the known limits and what may come next. Nothing here has a date.

## Known limits

- **Grading needs the Docker socket.** That is root-equivalent on the host, so a public, always-on server is not safe yet.
- **Tests and submitted code share one sandbox user.** Submitted code could try to write to the test runner's output. Forged results are detected as duplicates and fail, but a separate user would be stronger.
- **One shared organizer secret.** The name in the audit log is whatever the organizer typed at login.
- **Roster identity is first come, first served.** Anyone with the join code can claim a roster email. An organizer can reset the claim.
- **Cursor logs are best effort.** They may carry no token usage. Such tasks get a neutral cost score and are marked as incomplete.
- **Scores move until the session closes.** Efficiency is compared with the session median, which changes as people finish.
- **Downloads are checked, not signed.** The installer verifies SHA-256 against the same release, which catches damage but not a compromised release.
- **Large Go tasks compile slowly.** Every grading run starts with an empty build cache.

## Ideas

- Grading on a separate host or in a rootless runtime, as a step towards public sessions
- GitHub sign-in for public sessions and for organizers
- Signed releases and images
- A warm build cache in task images
- Questions written for each task instead of two general ones
- The CLI on npm, so `npx` works
- More public example tasks
