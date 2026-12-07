package migrations

import "github.com/pocketbase/pocketbase/core"

type relation struct {
	field   string
	target  string
	multi   bool
	cascade bool
	hidden  bool
}

type index struct {
	name    string
	unique  bool
	columns string
	where   string
}

type collectionSpec struct {
	name      string
	fields    []core.Field
	relations []relation
	indexes   []index
	listRule  *string
	viewRule  *string
}

const (
	maxJSONBytes   = 5 << 20
	maxUploadBytes = 25 << 20
)

func text(name string) core.Field { return &core.TextField{Name: name, Max: 0} }

func textMax(name string, max int) core.Field { return &core.TextField{Name: name, Max: max} }

func required(name string) core.Field { return &core.TextField{Name: name, Required: true} }

func boolean(name string) core.Field { return &core.BoolField{Name: name} }

func date(name string) core.Field { return &core.DateField{Name: name} }

func number(name string) core.Field { return &core.NumberField{Name: name} }

func integer(name string) core.Field { return &core.NumberField{Name: name, OnlyInt: true} }

func intRange(name string, min, max float64) core.Field {
	return &core.NumberField{Name: name, OnlyInt: true, Min: &min, Max: &max}
}

func jsonField(name string) core.Field { return &core.JSONField{Name: name, MaxSize: maxJSONBytes} }

func choice(name string, values ...string) core.Field {
	return &core.SelectField{Name: name, Values: values, MaxSelect: 1}
}

func file(name string, mimeTypes ...string) core.Field {
	return &core.FileField{Name: name, MaxSelect: 1, MaxSize: maxUploadBytes, MimeTypes: mimeTypes, Protected: true}
}

func timestamps() []core.Field {
	return []core.Field{
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	}
}

func rule(expr string) *string { return &expr }
