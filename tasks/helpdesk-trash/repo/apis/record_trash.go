package apis

import (
	"net/http"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/search"
	"github.com/pocketbase/pocketbase/tools/types"
)

func moveToTrashOnDelete(e *core.RequestEvent) error {
	collection, err := e.App.FindCachedCollectionByNameOrId(e.Request.PathValue("collection"))
	if err != nil || !core.IsTrashEnabled(e.App, collection) {
		return e.Next()
	}

	requestInfo, err := e.RequestInfo()
	if err != nil {
		return firstApiError(err, e.BadRequestError("", err))
	}

	if !requestInfo.HasSuperuserAuth() && collection.DeleteRule == nil {
		return e.ForbiddenError("Only superusers can perform this action.", nil)
	}

	ruleFunc := func(q *dbx.SelectQuery) error {
		if requestInfo.HasSuperuserAuth() || collection.DeleteRule == nil || *collection.DeleteRule == "" {
			return nil
		}

		resolver := core.NewRecordFieldResolver(e.App, collection, requestInfo, true)

		expr, err := search.FilterData(*collection.DeleteRule).BuildExpr(resolver)
		if err != nil {
			return err
		}

		q.AndWhere(expr)

		return resolver.UpdateQuery(q)
	}

	record, err := e.App.FindRecordById(collection, e.Request.PathValue("id"), ruleFunc)
	if err != nil || record == nil || core.IsTrashed(record) {
		return e.NotFoundError("", err)
	}

	record.Set(core.FieldNameTrashed, types.NowDateTime())

	if err := e.App.Save(record); err != nil {
		return firstApiError(err, e.BadRequestError("Failed to move the record to the trash.", err))
	}

	return e.NoContent(http.StatusNoContent)
}

func withoutTrashed(records []*core.Record) []*core.Record {
	kept := make([]*core.Record, 0, len(records))

	for _, record := range records {
		if !core.IsTrashed(record) {
			kept = append(kept, record)
		}
	}

	return kept
}
