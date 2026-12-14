package subsystems

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

type registryFieldsReader struct {
	registry *data.Registry
}

// Schema leaves the owning registry schema in place when the records engine
// projects fields. This source supplies instances of that schema.
func (registryFieldsReader) Schema(string) (values.Schema, bool) {
	return values.Schema{}, false
}

func (registryFieldsReader) ListsExternalRecords() bool { return true }

func (r registryFieldsReader) Rev() int64 { return r.registry.Revision() }

func (r registryFieldsReader) Load(ref values.Ref) (values.Record, error) {
	row, err := r.registry.FieldDefinition(ref.Kind, ref.ID)
	if err != nil {
		return values.Record{}, err
	}
	return values.NewRecord(ref, values.Schema{}, row.Fields, r, nil), nil
}

func (r registryFieldsReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	rows, err := r.registry.FieldDefinitions(spec.Kind)
	if err != nil {
		return values.RecordSet{}, err
	}
	records := make([]values.Record, 0, len(rows))
	for _, row := range rows {
		records = append(records, values.NewRecord(values.Ref{Kind: row.Kind, ID: row.ID}, values.Schema{}, row.Fields, r, nil))
	}
	return spec.SelectRecords(records, r), nil
}

func (r registryFieldsReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	return nil, nil
}
