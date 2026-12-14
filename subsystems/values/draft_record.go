package values

import (
	"maps"
	"slices"
)

// NewDraftRecord makes a screen-local record. Editing it replaces the draft
// snapshot without writing to the peer reader or to persistent storage.
func NewDraftRecord(ref Ref, schema Schema, raw Map, reader GraphReader) Record {
	record := NewRecord(ref, schema, CopyJSONMap(raw), reader, nil).withTransient(true)
	return record.withDraftWriter()
}

type draftRecordWriter struct{ record Record }

func (r Record) withDraftWriter() Record {
	r.writer = nil
	draft := r
	draft.writer = draftRecordWriter{record: r}
	return draft
}

func (w draftRecordWriter) Patch(_ Ref, fields Map) (SaveResult, error) {
	next := w.record
	next.raw = patchProperties(next.raw, fields)
	var rev int64
	if next.reader != nil {
		rev = next.reader.Rev()
	}
	return NewSaveResult(next.withDraftWriter(), rev, slices.Sorted(maps.Keys(fields))), nil
}

func (w draftRecordWriter) Relate(kind string, from, to Ref) (SaveResult, error) {
	return w.Patch(from, Map{kind: to})
}

func (w draftRecordWriter) Unrelate(kind string, from, _ Ref) (SaveResult, error) {
	return w.Patch(from, Map{kind: nil})
}

func (w draftRecordWriter) Archive(ref Ref) (SaveResult, error) {
	return w.Patch(ref, Map{"archiveStatus": "archived"})
}

func (w draftRecordWriter) Restore(ref Ref) (SaveResult, error) {
	return w.Patch(ref, Map{"archiveStatus": "active"})
}
