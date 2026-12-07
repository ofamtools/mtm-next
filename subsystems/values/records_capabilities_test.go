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
	}
	for _, name := range want {
		if !slices.Contains(names, name) {
			t.Errorf("writable Record.Capabilities() = %v, missing %q", names, name)
		}
	}
}
