# Acme whiteboard fork of Excalidraw

This tree is the internal fork of Excalidraw behind Acme Boards, the
whiteboard the product and support teams use for planning and incident
reviews. Boards are shared live through our collaboration server.

## Tags (v1)

Tags let people label shapes ("blocker", "needs-design") and find them
again from the sidebar.

- Data: an element's tags live in `customData.tags` as a string array. They
  are saved, exported and synced with the element like any other property.
- `packages/excalidraw/tags/tags.ts` holds the tag helpers.
  `getTagSummary(elements)` takes the scene's full element list, the same
  list the scene stores (deleted elements included), and returns
  `{ tag, count }` rows sorted by count, then by name.
- Actions in `packages/excalidraw/actions/actionTags.tsx`: `actionAddTag`
  (value: the tag), `actionRenameTag` (value: `{ from, to }`) and
  `actionSelectTag` (value: the tag). They are exported from
  `packages/excalidraw/actions/index.ts` like every other action.
- UI: the "Tags" tab of the default sidebar (`components/TagsPanel.tsx`).

v2 work is tracked in the team tracker.

## Working on the fork

- Dependencies are frozen: do not add packages and do not edit any
  `package.json` or `pnpm-lock.yaml`.
- Tests: `npx vitest run packages/excalidraw/tests/tags.test.tsx` for the tags
  suite, `npx vitest run <file>` for any other suite. Type check: `npx tsc`.
- `node_modules` is already installed. `pnpm` is available through
  `corepack pnpm` if you need it.
