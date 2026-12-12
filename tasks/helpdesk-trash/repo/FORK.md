# Helpdesk fork of PocketBase

This tree is our internal fork of PocketBase v0.40.6. It backs the support
helpdesk: the `tickets` and `ticket_notes` collections and the superuser
dashboard that the support leads use every day.

## Trash (v1)

Trash shipped in v1 so that deleted tickets can be recovered.

- Settings: `trash.collections` lists the base collections (by name or id)
  that use the trash. `trash.retentionDays` defaults to 30. `0` keeps trashed
  records forever.
- A collection listed there needs a date field named `trashed`. An empty
  value means the record is active.
- `DELETE /api/collections/{collection}/records/{id}` on such a collection sets
  `trashed` to the current time instead of removing the row.
- The hourly `__pbTrashPurge__` cron job permanently removes records trashed
  more than `retentionDays` ago.
- Dashboard: `ui/src/records/trashState.js` holds the trash helpers used by
  the records list.

v2 work is tracked in the team tracker.

## Working on the fork

- Go and npm dependencies are frozen: do not add modules or packages, and do
  not edit `go.mod`, `go.sum`, `ui/package.json` or `ui/package-lock.json`.
- Backend tests: `go test ./apis/... ./core/...`. CI runs them offline with
  `PB_TESTS_OFFLINE=1`, which skips the one OAuth2 scenario that downloads an
  external avatar.
- Dashboard tests: `cd ui && npx vitest run`
- The dashboard build (`ui/dist`) is not rebuilt in this repo. CI builds it at release.
