# Tags v2 for Acme Boards (BOARD-140, BOARD-152)

**From:** Hannah Okafor, Product Manager, Acme Boards
**Priority:** High

Acme Boards is our whiteboard, built on the Excalidraw fork in this repository. Tags shipped last month as a quick prototype, and teams now run their incident reviews and planning on them. Two things went wrong this week. On Tuesday a tag rename during an incident review reached nobody else in the room and quietly reverted a minute later. And the counts in the Tags tab disagree with what people see on the canvas on almost every board.

## What we need

- Work out why a renamed tag never reaches the other people on a shared board, and why Ctrl+Z does nothing after a rename. Fix it.
- Finish tags v2 as agreed in the tracker.
- Everything else in the editor keeps working the way it does today.

## Where things are

- `FORK.md` describes tags v1 and how to run the tests and the type check.
- The tracker has **BOARD-140** (the incident) and **BOARD-152** (tags v2). The comments on BOARD-152 are the spec.
- The incident record, the collaboration client logs from Tuesday and an excerpt of the affected board are in the data sources. The postmortem draft was written by the on-call engineer before anyone read the logs; check it against them before acting on it.

Done means the BOARD-140 cause is fixed, BOARD-152 holds, nothing else changes behaviour, and the change comes with tests.
