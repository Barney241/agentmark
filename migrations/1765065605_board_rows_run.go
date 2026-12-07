package migrations

import (
	"strings"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const boardRowsRunIndex = "idx_board_rows_run"

func init() {
	m.Register(addBoardRowsRun, func(app core.App) error { return nil })
}

func addBoardRowsRun(app core.App) error {
	runs, err := app.FindCollectionByNameOrId("runs")
	if err != nil {
		return err
	}
	board, err := app.FindCollectionByNameOrId("board_rows")
	if err != nil {
		return err
	}
	if board.Fields.GetByName("run") == nil {
		board.Fields.Add(&core.RelationField{Name: "run", CollectionId: runs.Id, MaxSelect: 1, CascadeDelete: true, Hidden: true})
	}
	if !hasUniqueRunIndex(board) {
		board.AddIndex(boardRowsRunIndex, true, "run", "run != ''")
	}
	if err := app.Save(board); err != nil {
		return err
	}
	return deleteBoardRowsWithoutRun(app)
}

func deleteBoardRowsWithoutRun(app core.App) error {
	_, err := app.DB().NewQuery("DELETE FROM board_rows WHERE run = '' OR run IS NULL").Execute()
	return err
}

func hasUniqueRunIndex(collection *core.Collection) bool {
	for _, index := range collection.Indexes {
		normalized := strings.ToLower(strings.Join(strings.Fields(index), " "))
		unique := strings.Contains(normalized, "unique index")
		onRun := strings.Contains(normalized, "(`run`)") || strings.Contains(normalized, "(run)")
		if unique && onRun {
			return true
		}
	}
	return false
}
