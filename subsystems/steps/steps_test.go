package steps_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/steps"
	"ofam.dev/mtm-next/subsystems/values"
)

type fakeStore struct {
	seq       int
	records   map[values.Ref]values.Record
	relations []fakeRelation
}

type fakeRelation struct {
	kind string
	from values.Ref
	to   values.Ref
}

func newFakeStore() *fakeStore {
	return &fakeStore{records: map[values.Ref]values.Record{}}
}

func (f *fakeStore) Load(ref values.Ref) (values.Record, error) {
	rec, ok := f.records[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("not found: %s", ref)
	}
	return rec, nil
}

func (f *fakeStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var out []values.Record
	for _, rec := range f.records {
		if spec.Kind != "" && rec.Kind() != spec.Kind {
			continue
		}
		if !spec.IncludeArchived && rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		out = append(out, rec)
	}
	return values.NewRecordSet(out, nil), nil
}

func (f *fakeStore) Create(kind string, fields values.Map) (values.Record, error) {
	f.seq++
	ref := values.Ref{Kind: kind, ID: fmt.Sprintf("%s-%03d", kind, f.seq)}
	raw := make(values.Map, len(fields)+1)
	maps.Copy(raw, fields)
	if _, ok := raw["archiveStatus"]; !ok {
		raw["archiveStatus"] = "active"
	}
	rec := values.NewRecord(ref, values.Schema{Kind: kind}, raw, nil, nil)
	f.records[ref] = rec
	return rec, nil
}

func (f *fakeStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	rec, ok := f.records[ref]
	if !ok {
		return values.SaveResult{}, fmt.Errorf("not found: %s", ref)
	}
	raw := rec.Raw()
	maps.Copy(raw, fields)
	updated := values.NewRecord(ref, rec.Schema(), raw, nil, nil)
	f.records[ref] = updated
	return values.NewSaveResult(updated, int64(f.seq), nil), nil
}

func (f *fakeStore) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	f.relations = append(f.relations, fakeRelation{kind: kind, from: from, to: to})
	rec := f.records[from]
	return values.NewSaveResult(rec, int64(f.seq), nil), nil
}

func (f *fakeStore) Archive(ref values.Ref) (values.SaveResult, error) {
	return f.Patch(ref, values.Map{"archiveStatus": "archived"})
}

func TestStepLifecycleAndOperations(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	task, err := store.Create("task", values.Map{"title": "Ship feature"})
	if err != nil {
		t.Fatal(err)
	}
	svc := steps.New(store)

	first, err := svc.Add(task.Ref(), steps.AddSpec{
		Title:     "Write API",
		Assignee:  "fable",
		AICapable: true,
		Notes:     "Use strict encapsulation",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Title() != "Write API" || first.TaskRef() != task.Ref() || first.Status() != steps.StatusPending ||
		first.Assignee() != "fable" || !first.AICapable() || first.CreatedBy() != "owner" || first.Order() != 0 ||
		first.Notes() != "Use strict encapsulation" {
		t.Fatalf("unexpected first step: %+v", first.ToMap())
	}

	// Blank title is allowed.
	blank, err := svc.Add(task.Ref(), steps.AddSpec{Title: "   "})
	if err != nil {
		t.Fatal(err)
	}
	if blank.Title() != "   " || blank.Order() != 1 || blank.AICapable() {
		t.Fatalf("unexpected blank step: %+v", blank.ToMap())
	}

	// Verify step_of relation edges were created.
	if len(store.relations) != 2 || store.relations[0].kind != steps.RelStepOf ||
		store.relations[0].from != first.Ref() || store.relations[0].to != task.Ref() {
		t.Fatalf("unexpected relations: %+v", store.relations)
	}

	// Step mutations via both handle and Service.
	toggled, err := first.ToggleAI()
	if err != nil || toggled.AICapable() {
		t.Fatalf("ToggleAI = %v, err = %v", toggled.AICapable(), err)
	}
	assigned, err := svc.Assign(first.Ref(), "owner")
	if err != nil || assigned.Assignee() != "owner" {
		t.Fatalf("Assign = %q, err = %v", assigned.Assignee(), err)
	}
	inProg, err := assigned.SetStatus(steps.StatusInProgress)
	if err != nil || inProg.Status() != steps.StatusInProgress {
		t.Fatalf("SetStatus = %q, err = %v", inProg.Status(), err)
	}
	if _, err := svc.SetStatus(first.Ref(), "bogus"); !errors.Is(err, steps.ErrInvalidStatus) {
		t.Fatalf("expected ErrInvalidStatus, got %v", err)
	}
	renamed, err := inProg.Rename("Write clean API")
	if err != nil || renamed.Title() != "Write clean API" {
		t.Fatalf("Rename = %q, err = %v", renamed.Title(), err)
	}
	noted, err := renamed.SetNotes("Updated notes")
	if err != nil || noted.Notes() != "Updated notes" {
		t.Fatalf("SetNotes = %q, err = %v", noted.Notes(), err)
	}

	loaded, err := svc.Open(first.Ref())
	if err != nil || loaded.Title() != "Write clean API" || loaded.Notes() != "Updated notes" || loaded.Status() != steps.StatusInProgress {
		t.Fatalf("Open = %+v, err = %v", loaded.ToMap(), err)
	}

	// Archive removes from ForTask list.
	if _, err := blank.Archive(); err != nil {
		t.Fatal(err)
	}
	list, err := svc.ForTask(task.Ref())
	if err != nil || len(list) != 1 || list[0].Ref() != first.Ref() {
		t.Fatalf("ForTask after archive = %v, err = %v", list, err)
	}

	// Order sorting respects explicit Order values.
	zero := 0
	earlier, err := svc.Add(task.Ref(), steps.AddSpec{Title: "First in order", Order: &zero})
	if err != nil {
		t.Fatal(err)
	}
	list, err = svc.ForTask(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	gotIDs := []string{list[0].ID(), list[1].ID()}
	wantIDs := []string{first.ID(), earlier.ID()}
	slices.Sort(wantIDs)
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("ForTask order = %v, want %v", gotIDs, wantIDs)
	}
}
