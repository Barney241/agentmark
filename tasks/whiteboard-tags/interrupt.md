# Update on BOARD-152 from Lucía (Design)

One addition before you finish. Removing a tag from the whole board is easy to hit by accident, and on a busy board it can strip dozens of shapes.

- The remove button in the Tags tab asks for confirmation first, with the number of shapes it affects: `Remove "blocker" from 4 shapes?`. Use the editor's own `ConfirmDialog` component, not `window.confirm`, and put the text in `en.json` with the other tag strings.
- Cancelling changes nothing and records nothing in the undo history.
- Only the Tags tab asks. `actionRemoveTag` itself stays without a confirmation step, so the API and anything else that runs the action keep working.
