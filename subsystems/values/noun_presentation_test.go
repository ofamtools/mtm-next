package values

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestProjectStatusBadgesFields(t *testing.T) {
	p := &NounPresentation{StatusBadges: []StatusBadgeSpec{
		{Field: "status", Prefix: "run:", SkipValues: []string{"none"}, Tone: "muted", ToneMap: map[string]string{"running": "info"}},
		{Field: "pane", WhenPresent: "sent", Tone: "muted", Setting: "showDispatch"},
		{Field: "missing", WhenPresent: "absent"},
	}}
	for _, tc := range []struct {
		name     string
		status   string
		settings SettingsReader
		want     []StatusBadge
	}{
		{"multiple", "running", nil, []StatusBadge{{Label: "run:running", Tone: "info"}, {Label: "sent", Tone: "muted"}}},
		{"fallback and default setting", "paused", boolSettings{}, []StatusBadge{{Label: "run:paused", Tone: "muted"}, {Label: "sent", Tone: "muted"}}},
		{"skip value", "none", nil, []StatusBadge{{Label: "sent", Tone: "muted"}}},
		{"empty and opted out", "", boolSettings{"showDispatch": false}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := NewRecord(Ref{Kind: "custom.run", ID: "one"}, Schema{}, Map{"status": tc.status, "pane": Ref{Kind: "pane", ID: "two"}}, nil, nil)
			if got := p.ProjectStatusBadges(rec, nil, tc.settings); !slices.Equal(got, tc.want) {
				t.Errorf("badges = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestProjectStatusBadgesRelated(t *testing.T) {
	makeRecord := func(kind, id, archive, status string) Record {
		return NewRecord(Ref{Kind: kind, ID: id}, Schema{}, Map{"archiveStatus": archive, "status": status}, nil, nil)
	}
	rec := makeRecord("task", "root", "active", "")
	activeLane := makeRecord("lane", "running", "active", "running")
	relatedTask := makeRecord("task", "origin", "active", "todo")
	reader := &drawerCountingReader{edges: map[Ref]map[string][]Record{
		rec.Ref(): {
			"lane": {
				activeLane,
				makeRecord("lane", "review", "active", "review"),
				makeRecord("lane", "archived", "archived", "running"),
				makeRecord("lane", "done", "active", "done"),
				relatedTask,
			},
			"derivedFrom": {relatedTask, activeLane},
		},
	}}
	p := &NounPresentation{StatusBadges: []StatusBadgeSpec{
		{RelatedKind: "lane", RelatedWhere: []PropertyPredicate{
			{Field: "archiveStatus", Op: "eq", Value: "active"},
			{Field: "status", Op: "neq", Value: "done"},
		}, CountPrefix: "⤹", Tone: "info"},
		{RelatedKind: "task", RelatedRelation: "derivedFrom", CountPrefix: "↵", Tone: "muted"},
		{RelatedRelation: "derivedFrom", CountPrefix: "all:"},
		{RelatedKind: "document", CountPrefix: "docs:"},
		{RelatedKind: "lane", CountPrefix: "disabled:", Setting: "showExtra"},
	}}
	want := []StatusBadge{{Label: "⤹2", Tone: "info"}, {Label: "↵1", Tone: "muted"}, {Label: "all:2"}}
	if got := p.ProjectStatusBadges(rec, reader, boolSettings{"showExtra": false}); !slices.Equal(got, want) {
		t.Errorf("badges = %+v, want %+v", got, want)
	}
	if reader.relatedCalls != 4 {
		t.Errorf("related calls = %d, want 4", reader.relatedCalls)
	}
	if got := p.ProjectStatusBadges(rec, nil, nil); len(got) != 0 {
		t.Errorf("badges with no reader = %+v", got)
	}
}

func TestProjectStatusBadgesBatchUsesSingleBatchPass(t *testing.T) {
	schema := Schema{
		Kind: "custom.job",
		Presentation: &NounPresentation{StatusBadges: []StatusBadgeSpec{
			{Field: "state", Prefix: "job:", ToneMap: map[string]string{"active": "state.working"}},
			{RelatedKind: "lane", CountPrefix: "⤹", Tone: "info"},
		}},
	}
	reader := &drawerCountingReader{edges: map[Ref]map[string][]Record{}}
	var rows []Record
	for _, id := range []string{"j1", "j2", "j3"} {
		ref := Ref{Kind: "custom.job", ID: id}
		lane := NewRecord(Ref{Kind: "lane", ID: "l-" + id}, Schema{Kind: "lane"}, Map{"archiveStatus": "active"}, nil, nil)
		reader.edges[ref] = map[string][]Record{"lane": {lane}}
		rows = append(rows, NewRecord(ref, schema, Map{"state": "active"}, reader, nil))
	}
	got := ProjectStatusBadgesBatch(rows, reader, nil)
	if reader.relatedBatchCalls != 1 || reader.relatedCalls != 0 {
		t.Fatalf("batch calls=%d single calls=%d, want 1 batch and 0 single", reader.relatedBatchCalls, reader.relatedCalls)
	}
	want := []StatusBadge{{Label: "job:active", Tone: "state.working"}, {Label: "⤹1", Tone: "info"}}
	for _, rec := range rows {
		if !slices.Equal(got[rec.Ref()], want) {
			t.Errorf("%s badges = %+v, want %+v", rec.Ref(), got[rec.Ref()], want)
		}
	}
}

func TestStatusBadgeSpecJSONAndClone(t *testing.T) {
	var p NounPresentation
	err := json.Unmarshal([]byte(`{"statusBadges":[{"field":"status","skipValues":["none"],"toneMap":{"done":"muted"},"relatedWhere":[{"field":"archiveStatus","op":"eq","value":"active"}]}]}`), &p)
	if err != nil {
		t.Fatal(err)
	}
	clone := p.Clone()
	spec := &clone.StatusBadges[0]
	spec.Field = "other"
	spec.SkipValues[0] = "done"
	spec.ToneMap["done"] = "success"
	spec.RelatedWhere[0].Value = "archived"
	if src := p.StatusBadges[0]; src.Field != "status" || src.SkipValues[0] != "none" || src.ToneMap["done"] != "muted" || src.RelatedWhere[0].Value != "active" {
		t.Errorf("clone changed original: %+v", src)
	}
}

func TestNounPresentationRoundTripAndClone(t *testing.T) {
	orig := &NounPresentation{
		Card: CardSpec{
			Icon:           "☐",
			Color:          "noun.task",
			BgColor:        "noun.task.bg",
			AccentTone:     "info",
			EyebrowFields:  []string{"workStatus", "priority"},
			SubtitleField:  "parent",
			PreviewField:   "description",
			MetaFields:     []string{"repo", "agentAssignee"},
			ToggleFields:   []string{"starStatus", "forAgent"},
			RelationBadges: []string{"lane", "pane"},
		},
		Show: ShowSpec{
			Hero: ShowHeroSpec{
				TitleField:     "title",
				SubtitleFields: []string{"parent", "repo"},
				BadgeFields:    []string{"workStatus", "priority"},
				ToggleFields:   []string{"starStatus"},
			},
			Sections: []ShowSectionSpec{
				{ID: "brief", Title: "Brief", Kind: "prose", Fields: []string{"description"}},
			},
		},
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var decoded NounPresentation
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Card.EffectiveColor() != "noun.task" || decoded.Card.BgColor != "noun.task.bg" {
		t.Fatalf("decoded colors = %+v", decoded.Card)
	}
	cloned := decoded.Clone()
	cloned.Card.EyebrowFields[0] = "mutated"
	cloned.Show.Sections[0].Fields[0] = "mutated"
	if decoded.Card.EyebrowFields[0] != "workStatus" || decoded.Show.Sections[0].Fields[0] != "description" {
		t.Fatalf("Clone did not isolate slices")
	}

	fallback := CardSpec{AccentTone: "accent"}
	if fallback.EffectiveColor() != "accent" {
		t.Fatalf("EffectiveColor fallback = %q, want accent", fallback.EffectiveColor())
	}
}

func TestRecordSetWithPresentations(t *testing.T) {
	taskPres := &NounPresentation{Card: CardSpec{Icon: "☐", Color: "noun.task", BgColor: "noun.task.bg"}}
	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, Schema{Kind: "task"}, Map{"title": "One"}, nil, nil)
	set := NewRecordSet([]Record{rec}, nil).WithPresentations(func(kind string) *NounPresentation {
		if kind == "task" {
			return taskPres
		}
		return nil
	})
	got := set.Items()[0].Schema().Presentation
	if got == nil || got.Card.Color != "noun.task" {
		t.Fatalf("presentation not attached: %+v", got)
	}
}
