package values

import (
	"slices"
	"testing"
)

type stubRecordWriter struct{}

func (stubRecordWriter) Patch(Ref, Map) (SaveResult, error)            { return SaveResult{}, nil }
func (stubRecordWriter) Relate(string, Ref, Ref) (SaveResult, error)   { return SaveResult{}, nil }
func (stubRecordWriter) Unrelate(string, Ref, Ref) (SaveResult, error) { return SaveResult{}, nil }
func (stubRecordWriter) Archive(Ref) (SaveResult, error)               { return SaveResult{}, nil }
func (stubRecordWriter) Restore(Ref) (SaveResult, error)               { return SaveResult{}, nil }

func TestRecordCapabilitiesRequireWriter(t *testing.T) {
	t.Parallel()
	ref := Ref{Kind: "task", ID: "t1"}
	schema := Schema{Kind: "task"}
	raw := Map{"title": "Test task"}

	readOnly := NewRecord(ref, schema, raw, nil, nil)
	if caps := readOnly.Capabilities(); len(caps) != 0 {
		t.Fatalf("read-only Record.Capabilities() = %+v, want empty", caps)
	}

	writable := NewRecord(ref, schema, raw, nil, stubRecordWriter{})
	var names []string
	for _, c := range writable.Capabilities() {
		names = append(names, c.Name)
	}
	want := []string{
		"task.archive",
		"record.set",
		"record.prop.set",
		"record.prop.toggle",
		"record.archive",
		"record.star",
		"record.markRead",
		"record.markUnread",
		"record.toggleRead",
	}
	for _, name := range want {
		if !slices.Contains(names, name) {
			t.Errorf("writable Record.Capabilities() = %v, missing %q", names, name)
		}
	}
	if slices.Contains(names, "record.rename") {
		t.Errorf("Record without title field in schema should not expose record.rename: %v", names)
	}
}

func TestRecordRenameCapabilityGatedByTitleSchema(t *testing.T) {
	t.Parallel()
	withTitle := NewRecord(
		Ref{Kind: "lane", ID: "l1"},
		Schema{Kind: "lane", Fields: []Field{{Name: "title", Kind: FieldText}}},
		Map{"title": "Old title"},
		nil,
		stubRecordWriter{},
	)
	withoutTitle := NewRecord(
		Ref{Kind: "tag", ID: "t1"},
		Schema{Kind: "tag", Fields: []Field{{Name: "name", Kind: FieldText}}},
		Map{"name": "backend"},
		nil,
		stubRecordWriter{},
	)

	hasCap := func(rec Record, name string) bool {
		for _, c := range rec.Capabilities() {
			if c.Name == name {
				return true
			}
		}
		return false
	}
	if !hasCap(withTitle, "record.rename") {
		t.Fatalf("record with title in schema missing record.rename capability")
	}
	if hasCap(withoutTitle, "record.rename") {
		t.Fatalf("record without title in schema must not expose record.rename capability")
	}
}
