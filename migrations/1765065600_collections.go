package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(createCollections, dropCollections)
}

func createCollections(app core.App) error {
	return createFromSpecs(app, schema())
}

func createFromSpecs(app core.App, specs []collectionSpec) error {
	for _, spec := range specs {
		collection := core.NewBaseCollection(spec.name)
		for _, field := range spec.fields {
			collection.Fields.Add(field)
		}
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	for _, spec := range specs {
		collection, err := app.FindCollectionByNameOrId(spec.name)
		if err != nil {
			return err
		}
		for _, rel := range spec.relations {
			target, err := app.FindCollectionByNameOrId(rel.target)
			if err != nil {
				return err
			}
			maxSelect := 1
			if rel.multi {
				maxSelect = 0
			}
			collection.Fields.Add(&core.RelationField{
				Name:          rel.field,
				CollectionId:  target.Id,
				MaxSelect:     maxSelect,
				CascadeDelete: rel.cascade,
				Hidden:        rel.hidden,
			})
		}
		for _, idx := range spec.indexes {
			collection.AddIndex(idx.name, idx.unique, idx.columns, idx.where)
		}
		collection.ListRule = spec.listRule
		collection.ViewRule = spec.viewRule
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	return nil
}

func dropCollections(app core.App) error {
	return dropFromSpecs(app, schema())
}

func dropFromSpecs(app core.App, specs []collectionSpec) error {
	for _, spec := range specs {
		collection, err := app.FindCollectionByNameOrId(spec.name)
		if err != nil {
			continue
		}
		for _, rel := range spec.relations {
			collection.Fields.RemoveByName(rel.field)
		}
		collection.Indexes = nil
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	for i := len(specs) - 1; i >= 0; i-- {
		collection, err := app.FindCollectionByNameOrId(specs[i].name)
		if err != nil {
			continue
		}
		if err := app.Delete(collection); err != nil {
			return err
		}
	}
	return nil
}
