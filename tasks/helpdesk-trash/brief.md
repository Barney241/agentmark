# Helpdesk trash v2 (HELP-81, HELP-77)

**From:** Noor Haddad, Engineering Manager, Support Tools
**Priority:** High

Our helpdesk runs on the PocketBase fork in this repository. Trash v1 shipped last month so deleted tickets could be recovered, yet on 1 December 41 tickets vanished overnight and nobody could bring them back. Ines restored them from the midnight backup, but the tickets created after midnight are gone.

## What we need

- Find out why tickets disappeared even though the trash is enabled for them, and fix it.
- Finish trash v2 as agreed in the tracker: the API changes and the dashboard changes.
- Everything that works today keeps working: deleting a ticket from any client, and every collection that does not use the trash.

## Where things are

- `FORK.md` describes trash v1 and how to run the backend and dashboard tests.
- The tracker has **HELP-77** (the incident) and **HELP-81** (trash v2). The comments on HELP-81 are the spec.
- The incident record, the request logs from that night and the production settings export are in the data sources. The postmortem draft was written at 6 am by the on-call engineer; check it against the logs before acting on it.

Done means the HELP-77 cause is fixed, HELP-81 holds for the API and the dashboard, nothing else changes behaviour, and the change comes with tests.
