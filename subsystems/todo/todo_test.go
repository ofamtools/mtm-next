package todo_test

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/todo"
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
	return values.NewSaveResult(f.records[from], int64(f.seq), nil), nil
}

type fakeSettings struct {
	vals map[string]any
}

func newFakeSettings() *fakeSettings {
	return &fakeSettings{vals: map[string]any{}}
}

func (s *fakeSettings) String(key, fallback string) string {
	if v, ok := s.vals[key].(string); ok {
		return v
	}
	return fallback
}

func (s *fakeSettings) Int(key string, fallback int) int {
	if v, ok := s.vals[key].(int); ok {
		return v
	}
	return fallback
}

func (s *fakeSettings) Set(key string, value any) error {
	s.vals[key] = value
	return nil
}

type fakeSteps struct {
	byTask map[values.Ref][]values.Map
}

func (f *fakeSteps) ForTask(taskRef values.Ref) ([]values.Map, error) {
	return f.byTask[taskRef], nil
}

func TestActiveKeyEODHourAndRetireCursor(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	settings := newFakeSettings()
	svc := todo.New(store, settings, nil)

	// Default eodHour=0 -> calendar day.
	morning := time.Date(2026, 12, 17, 2, 30, 0, 0, time.Local)
	if got := svc.ActiveKey(morning); got != "2026-12-17" {
		t.Fatalf("ActiveKey(eod=0) = %q, want 2026-12-17", got)
	}

	// eodHour=4 -> 2:30 AM still belongs to previous day.
	_ = settings.Set(todo.SettingEODHour, 4)
	if svc.EODHour() != 4 {
		t.Fatalf("EODHour = %d, want 4", svc.EODHour())
	}
	if got := svc.ActiveKey(morning); got != "2026-12-16" {
		t.Fatalf("ActiveKey(eod=4, 2:30am) = %q, want 2026-12-16", got)
	}
	afterEOD := time.Date(2026, 12, 17, 4, 0, 0, 0, time.Local)
	if got := svc.ActiveKey(afterEOD); got != "2026-12-17" {
		t.Fatalf("ActiveKey(eod=4, 4:00am) = %q, want 2026-12-17", got)
	}

	// RetireToday increments sequence cursor for today and auto-resets next day.
	key2, err := svc.RetireToday(afterEOD)
	if err != nil || key2 != "2026-12-17#2" || svc.ActiveKey(afterEOD) != "2026-12-17#2" {
		t.Fatalf("RetireToday #1 = %q (active=%q), err=%v", key2, svc.ActiveKey(afterEOD), err)
	}
	key3, err := svc.RetireToday(afterEOD)
	if err != nil || key3 != "2026-12-17#3" || svc.ActiveKey(afterEOD) != "2026-12-17#3" {
		t.Fatalf("RetireToday #2 = %q (active=%q), err=%v", key3, svc.ActiveKey(afterEOD), err)
	}
	nextDay := time.Date(2026, 12, 18, 9, 0, 0, 0, time.Local)
	if got := svc.ActiveKey(nextDay); got != "2026-12-18" {
		t.Fatalf("ActiveKey(next day) = %q, want 2026-12-18 (auto-reset)", got)
	}
}

func TestTodaySubtasksBlankRowsStepsRetirePastAndRollover(t *testing.T) {
	t.Parallel()
	store := newFakeStore()
	settings := newFakeSettings()
	steps := &fakeSteps{byTask: map[values.Ref][]values.Map{}}
	svc := todo.New(store, settings, steps)

	day1 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)

	// Unrelated backlog task without todoDate must NOT appear in Today or PastDays.
	_, err := store.Create("task", values.Map{"title": "Backlog item", "workStatus": "todo"})
	if err != nil {
		t.Fatal(err)
	}

	// Add root task, recursive subtasks (without todoDate!), blank spacer row, and existing tagged task.
	root, err := svc.AddTask(day1, "Prepare launch", values.Ref{})
	if err != nil {
		t.Fatal(err)
	}
	childOpen, err := svc.AddTask(day1, "Write docs", root.Ref())
	if err != nil {
		t.Fatal(err)
	}
	grandChildOpen, err := svc.AddTask(day1, "Add examples", childOpen.Ref())
	if err != nil {
		t.Fatal(err)
	}
	childDone, err := svc.AddTask(day1, "Cut branch", root.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Patch(childDone.Ref(), values.Map{"workStatus": "done"}); err != nil {
		t.Fatal(err)
	}
	blank, err := svc.AddTask(day1, "  ", values.Ref{})
	if err != nil {
		t.Fatal(err)
	}
	steps.byTask[root.Ref()] = []values.Map{{"id": "step-1", "title": "Run checks", "aiCapable": true}}

	existing, err := store.Create("task", values.Map{"title": "Existing task"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TagTask(day1, existing.Ref()); err != nil {
		t.Fatal(err)
	}

	today, err := svc.Today(day1)
	if err != nil {
		t.Fatal(err)
	}
	if !today.IsActive() || today.Key() != "2026-12-17" {
		t.Fatalf("today bucket = %+v", today.ToMap())
	}
	if len(today.Tasks()) != 3 {
		t.Fatalf("today root tasks = %d, want 3 (root, blank, existing)", len(today.Tasks()))
	}
	// Open: root, childOpen, grandChildOpen, existing = 4; Done: childDone = 1; Blank spacer excluded from open.
	if today.OpenCount() != 4 || today.DoneCount() != 1 {
		t.Fatalf("counts = %d open / %d done, want 4/1", today.OpenCount(), today.DoneCount())
	}
	rootNode := today.Tasks()[0]
	if rootNode.Ref() != root.Ref() || len(rootNode.Children()) != 2 || len(rootNode.Steps()) != 1 {
		t.Fatalf("rootNode = %+v", rootNode.ToMap())
	}
	if rootNode.Children()[0].Depth() != 1 || len(rootNode.Children()[0].Children()) != 1 ||
		rootNode.Children()[0].Children()[0].Ref() != grandChildOpen.Ref() ||
		rootNode.Children()[0].Children()[0].Depth() != 2 {
		t.Fatalf("recursive subtask tree mismatch: %+v", rootNode.ToMap())
	}
	if !today.Tasks()[1].IsBlank() || today.Tasks()[1].Ref() != blank.Ref() {
		t.Fatalf("blank row missing: %+v", today.Tasks()[1].ToMap())
	}

	// RetireToday starts an empty Today bucket and moves the previous list to PastDays.
	nextKey, err := svc.RetireToday(day1)
	if err != nil || nextKey != "2026-12-17#2" {
		t.Fatalf("RetireToday = %q, err=%v", nextKey, err)
	}
	emptyToday, err := svc.Today(day1)
	if err != nil || len(emptyToday.Tasks()) != 0 || emptyToday.Key() != "2026-12-17#2" {
		t.Fatalf("Today after retire = %+v, err=%v", emptyToday.ToMap(), err)
	}
	past, err := svc.PastDays(day1)
	if err != nil || len(past) != 1 || past[0].Key() != "2026-12-17" || past[0].IsActive() || past[0].OpenCount() != 4 || past[0].DoneCount() != 1 {
		t.Fatalf("PastDays = %+v, err=%v", past, err)
	}

	// Rollover root into the new active bucket including open subtasks (excluding done subtasks).
	rolled, err := svc.Rollover(day1, root.Ref(), true)
	if err != nil {
		t.Fatal(err)
	}
	rolledFrom, _ := rolled.Field("rolledFrom").AsRef()
	if rolledFrom != root.Ref() || rolled.Field("todoDate").DisplayText() != "2026-12-17#2" {
		t.Fatalf("rolled task fields = %+v", rolled.Raw())
	}
	afterRollover, err := svc.Today(day1)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRollover.Tasks()) != 1 {
		t.Fatalf("Today after rollover tasks = %d, want 1", len(afterRollover.Tasks()))
	}
	rolledNode := afterRollover.Tasks()[0]
	if rolledNode.RolledFrom() != root.Ref() || len(rolledNode.Children()) != 1 ||
		rolledNode.Children()[0].Title() != "Write docs" ||
		rolledNode.Children()[0].RolledFrom() != childOpen.Ref() ||
		len(rolledNode.Children()[0].Children()) != 1 ||
		rolledNode.Children()[0].Children()[0].RolledFrom() != grandChildOpen.Ref() {
		t.Fatalf("rolledNode tree = %+v", rolledNode.ToMap())
	}
	// Verify rolled_from relation edges created for root + 2 open subtasks = 3 edges.
	if len(store.relations) != 3 {
		t.Fatalf("rolled_from relations = %d, want 3: %+v", len(store.relations), store.relations)
	}
}
