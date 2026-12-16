package values

import (
	"fmt"
	"testing"
)

func draftWorld() (*followTestReader, []Record) {
	reader := &followTestReader{rev: 1, records: map[string][]Record{}}
	pane := NewRecord(Ref{Kind: "pane", ID: "p1"}, Schema{}, Map{"title": "Fable 5.2", "runStatus": "idle"}, reader, nil)
	dead := NewRecord(Ref{Kind: "pane", ID: "p2"}, Schema{}, Map{"title": "Old agent", "runStatus": "dead"}, reader, nil)
	tasks := []Record{
		NewRecord(Ref{Kind: "task", ID: "a"}, Schema{}, Map{"title": "Task A", "agentDispatchedPane": pane.Ref()}, reader, nil),
		NewRecord(Ref{Kind: "task", ID: "b"}, Schema{}, Map{"title": "Task B"}, reader, nil),
		NewRecord(Ref{Kind: "task", ID: "c"}, Schema{}, Map{"title": "Task C", "agentDispatchedPane": dead.Ref()}, reader, nil),
	}
	reader.records["pane"] = []Record{pane, dead}
	reader.records["task"] = tasks
	return reader, tasks
}

func draftFollower() Region {
	input := NewTextInput("chat/input", "", "", "insert", nil, nil).Addressable(Map{
		"recipientAgentField": "agentDispatchedPane", "recipientAgentStatusField": "runStatus",
		"recipientAgentDeadValues": []any{"dead", "exited"},
	})
	return NewRegion(RegionSpec{ID: "chat", Kind: RegionDetail, Follows: "tasks", Source: SourceConfig{From: SourceRecord}, Input: &input})
}

func follow(t *testing.T, r Region, rec Record, reader *followTestReader) Region {
	t.Helper()
	next, err := r.followCollection(rec, Route{View: "work"}, reader, reader.Rev())
	if err != nil {
		t.Fatal(err)
	}
	return next.addressDraft(reader)
}

func typeDraft(r Region, text string) Region {
	return r.UpdateInput(func(t TextInput) TextInput { return t.Insert(text) })
}

func requireDraft(t *testing.T, r Region, value string, recipient Ref, label string) {
	t.Helper()
	input, ok := r.Input()
	if !ok {
		t.Fatal("the follower lost its input")
	}
	if input.Value() != value || input.Recipient() != recipient || input.RecipientLabel() != label {
		t.Fatalf("draft = %q to %s (%q), want %q to %s (%q)", input.Value(), input.Recipient(), input.RecipientLabel(), value, recipient, label)
	}
}

func TestFollowerKeepsOneDraftPerRecord(t *testing.T) {
	t.Parallel()
	reader, tasks := draftWorld()
	a, b := tasks[0], tasks[1]
	r := follow(t, draftFollower(), a, reader)
	requireDraft(t, r, "", a.Ref(), "To Fable 5.2 on Task A")

	r = follow(t, typeDraft(r, "for A"), b, reader)
	requireDraft(t, r, "", b.Ref(), "To a new agent on Task B")

	r = follow(t, typeDraft(r, "for B"), a, reader)
	requireDraft(t, r, "for A", a.Ref(), "To Fable 5.2 on Task A")

	r = follow(t, r, b, reader)
	requireDraft(t, r, "for B", b.Ref(), "To a new agent on Task B")
}

func TestFollowerDraftNamesNoDeadAgent(t *testing.T) {
	t.Parallel()
	reader, tasks := draftWorld()
	r := follow(t, draftFollower(), tasks[2], reader)
	requireDraft(t, r, "", tasks[2].Ref(), "To a new agent on Task C")
}

func TestFollowerDraftTypedBeforeAnyRecordGoesToTheFirst(t *testing.T) {
	t.Parallel()
	reader, tasks := draftWorld()
	r := follow(t, typeDraft(draftFollower(), "early"), tasks[0], reader)
	requireDraft(t, r, "early", tasks[0].Ref(), "To Fable 5.2 on Task A")
}

func TestFollowerCacheNeverEvictsUnsentText(t *testing.T) {
	t.Parallel()
	reader, tasks := draftWorld()
	r := typeDraft(follow(t, draftFollower(), tasks[0], reader), "keep me")
	for i := range maxScopedNavs + 4 {
		rec := NewRecord(Ref{Kind: "task", ID: fmt.Sprintf("x%02d", i)}, Schema{}, Map{"title": fmt.Sprintf("Extra %d", i)}, reader, nil)
		reader.records["task"] = append(reader.records["task"], rec)
		r = follow(t, r, rec, reader)
	}
	if len(r.scopedNav) > maxScopedNavs {
		t.Fatalf("cache holds %d records, more than %d", len(r.scopedNav), maxScopedNavs)
	}
	r = follow(t, r, tasks[0], reader)
	requireDraft(t, r, "keep me", tasks[0].Ref(), "To Fable 5.2 on Task A")
}

func TestUnaddressedInputsStayWithTheRegion(t *testing.T) {
	t.Parallel()
	reader, tasks := draftWorld()
	input := NewTextInput("filter", "", "", "insert", nil, nil)
	r := NewRegion(RegionSpec{ID: "list", Kind: RegionDetail, Follows: "tasks", Source: SourceConfig{From: SourceRecord}, Input: &input})
	r = typeDraft(follow(t, r, tasks[0], reader), "query")
	r = follow(t, r, tasks[1], reader)
	if got, _ := r.Input(); got.Value() != "query" || got.IsAddressable() {
		t.Fatalf("a filter input moved with the record: %q", got.Value())
	}
}

type relatedDraftReader struct {
	*followTestReader
	related []Record
}

func (r relatedDraftReader) Related(Ref, string) ([]Record, error) { return r.related, nil }

type boolSettings map[string]bool

func (s boolSettings) String(_, fallback string) string { return fallback }
func (s boolSettings) Int(_ string, fallback int) int   { return fallback }
func (s boolSettings) Bool(key string, fallback bool) bool {
	if v, ok := s[key]; ok {
		return v
	}
	return fallback
}

func TestFollowerSourcesHonourSettings(t *testing.T) {
	t.Parallel()
	base, tasks := draftWorld()
	root := NewRecord(Ref{Kind: "lane", ID: "root"}, Schema{}, Map{"title": "Root lane"}, base, nil)
	child := NewRecord(Ref{Kind: "lane", ID: "child"}, Schema{}, Map{"title": "Child lane", "parentLane": root.Ref()}, base, nil)
	base.records["lane"] = []Record{root, child}
	reader := relatedDraftReader{followTestReader: base, related: []Record{child}}
	r := NewRegion(RegionSpec{ID: "lanes", Kind: RegionList, Follows: "tasks",
		Source: SourceConfig{From: SourceRelated, Kind: "lane", RootField: "parentLane", RootSetting: "work.rootLanesOnly"}})
	for _, tt := range []struct {
		on   bool
		want Ref
	}{{true, root.Ref()}, {false, child.Ref()}} {
		next, err := r.followCollectionTargets(tasks[0], Route{View: "work"}, reader, base.Rev(), nil, boolSettings{"work.rootLanesOnly": tt.on})
		if err != nil {
			t.Fatal(err)
		}
		if rows := next.Nav().Items().Items(); len(rows) != 1 || rows[0].Ref() != tt.want {
			t.Errorf("rootLanesOnly=%v shows %v, want %s", tt.on, rows, tt.want)
		}
	}
}
