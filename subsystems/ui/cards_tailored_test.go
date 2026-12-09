package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func tailoredFixture(t *testing.T) (*fakeGraph, *ViewRegistry) {
	t.Helper()
	g, views, _, _ := setup(t)

	g.schemas["task"] = values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", Icon: "☐", SummaryField: "title",
		DefaultColumns: []string{"title", "workStatus", "priority"},
		Fields: []values.Field{
			{Name: "title", Label: "Title", Kind: values.FieldText},
			{Name: "description", Label: "Description", Kind: values.FieldText},
			{Name: "workStatus", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "todo", Label: "Todo", Tone: "state.planned"},
				{Value: "active", Label: "Active", Tone: "state.working"},
				{Value: "blocked", Label: "Blocked", Tone: "state.blocked"},
				{Value: "done", Label: "Done", Tone: "state.done.dim"},
			}},
			{Name: "priority", Label: "Priority", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "P0"}, {Value: "P1"}, {Value: "P2"},
			}},
			{Name: "parent", Label: "Parent", Kind: values.FieldRef, RefKind: "task"},
			{Name: "repo", Label: "Repo", Kind: values.FieldText},
			{Name: "agentAssignee", Label: "Agent assignee", Kind: values.FieldText},
			values.Field{Name: "starStatus", Label: "Star", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "unstarred", Label: "Unstarred"},
				{Value: "starred", Label: "Starred", Tone: "warning"},
			}}.WithPresentation(values.Map{"on": "starred", "off": "unstarred", "onLabel": "★ Starred", "offLabel": "☆ Star"}),
			{Name: "forAgent", Label: "For agent", Kind: values.FieldBool},
		},
		Presentation: &values.NounPresentation{
			Card: values.CardSpec{
				Icon: "☐", AccentTone: "info",
				EyebrowFields:  []string{"workStatus", "priority"},
				SubtitleField:  "parent",
				PreviewField:   "description",
				MetaFields:     []string{"repo", "agentAssignee"},
				ToggleFields:   []string{"starStatus", "forAgent"},
				RelationBadges: []string{"lane", "document"},
			},
		},
	}

	g.schemas["pane"] = values.Schema{
		Kind: "pane", Title: "Pane", Plural: "Panes", Icon: "▣", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "cwd", Kind: values.FieldText},
			{Name: "command", Kind: values.FieldText},
			{Name: "harness", Kind: values.FieldText},
			{Name: "pid", Kind: values.FieldNumber},
			{Name: "runStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "running", Tone: "state.working"},
				{Value: "idle", Tone: "muted"},
				{Value: "dead", Tone: "state.errored"},
			}},
			{Name: "pinned", Label: "Pinned", Kind: values.FieldBool},
		},
		Presentation: &values.NounPresentation{
			Card: values.CardSpec{
				Icon: "▣", AccentTone: "accent",
				EyebrowFields: []string{"runStatus", "harness"},
				SubtitleField: "cwd",
				PreviewField:  "command",
				MetaFields:    []string{"pid"},
				ToggleFields:  []string{"pinned"},
			},
		},
	}

	g.schemas["lane"] = values.Schema{
		Kind: "lane", Title: "Lane", Plural: "Lanes", Icon: "≡", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "branch", Kind: values.FieldText},
			{Name: "summary", Kind: values.FieldText},
			{Name: "repo", Kind: values.FieldText},
			{Name: "laneStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "planned", Tone: "state.planned"},
				{Value: "running", Tone: "state.working"},
				{Value: "review", Tone: "state.review"},
			}},
		},
		Presentation: &values.NounPresentation{
			Card: values.CardSpec{
				Icon: "≡", AccentTone: "info",
				EyebrowFields: []string{"laneStatus"},
				SubtitleField: "branch",
				PreviewField:  "summary",
				MetaFields:    []string{"repo"},
			},
		},
	}

	g.schemas["question"] = values.Schema{
		Kind: "question", Title: "Question", Plural: "Questions", Icon: "?", SummaryField: "prompt",
		Fields: []values.Field{
			{Name: "prompt", Kind: values.FieldText},
			{Name: "answer", Kind: values.FieldText},
			{Name: "status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "open", Tone: "state.needs-input"},
				{Value: "answered", Tone: "state.done.dim"},
				{Value: "dismissed", Tone: "muted"},
			}},
			{Name: "questionKind", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "qa"}, {Value: "decision"},
			}},
			{Name: "task", Kind: values.FieldRef, RefKind: "task"},
		},
		Presentation: &values.NounPresentation{
			Card: values.CardSpec{
				Icon: "?", AccentTone: "warning",
				EyebrowFields: []string{"status", "questionKind"},
				SubtitleField: "task",
				PreviewField:  "answer",
			},
		},
	}

	g.schemas["setting"] = values.Schema{
		Kind: "setting", Title: "Setting", Plural: "Settings", Icon: "⚙", SummaryField: "key",
		Fields: []values.Field{
			{Name: "key", Kind: values.FieldText},
			{Name: "value", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "tailored"}, {Value: "editorial"}, {Value: "compact"}, {Value: "classic"},
			}},
			{Name: "description", Kind: values.FieldText},
			{Name: "scopes", Kind: values.FieldList},
		},
		Presentation: &values.NounPresentation{
			Card: values.CardSpec{
				Icon: "⚙", AccentTone: "accent",
				EyebrowFields: []string{"value"},
				PreviewField:  "description",
				MetaFields:    []string{"scopes"},
			},
		},
	}

	g.schemas["pr"] = values.Schema{
		Kind: "pr", Title: "Pull Request", Plural: "Pull Requests", Icon: "⇅", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "headBranch", Kind: values.FieldText},
			{Name: "url", Kind: values.FieldText},
			{Name: "repo", Kind: values.FieldText},
			{Name: "author", Kind: values.FieldText},
			{Name: "state", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "open"}, {Value: "merged"}, {Value: "closed"},
			}},
			{Name: "checks", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "passing"}, {Value: "failing"}, {Value: "pending"}, {Value: "none"},
			}},
			{Name: "draft", Label: "Draft", Kind: values.FieldBool},
		},
		Presentation: &values.NounPresentation{
			Card: values.CardSpec{
				Icon: "⇅", AccentTone: "success",
				EyebrowFields: []string{"state", "checks"},
				SubtitleField: "headBranch",
				PreviewField:  "url",
				MetaFields:    []string{"repo", "author"},
				ToggleFields:  []string{"draft"},
			},
		},
	}

	return g, views
}

func TestTailoredNounCardsMultiZoneHierarchy(t *testing.T) {
	t.Parallel()

	g, views := tailoredFixture(t)
	g.add("task", "root", values.Map{"title": "Rich UI Overhaul", "workStatus": "active"})
	g.add("task", "w3", values.Map{
		"title":         "Tailored noun cards",
		"workStatus":    "active",
		"priority":      "P0",
		"parent":        values.Ref{Kind: "task", ID: "root"},
		"description":   "Multi-zone cards driven purely by declarative CardSpec.",
		"repo":          "mtm-next",
		"agentAssignee": "claude-opus",
		"starStatus":    "starred",
		"forAgent":      true,
	})
	g.add("pane", "p9", values.Map{
		"title":     "worker-pane",
		"runStatus": "running",
		"harness":   "claude-opus",
		"cwd":       "/proj/mtm-next",
		"command":   "claude --print",
		"pid":       4242,
		"pinned":    true,
	})
	g.add("lane", "l9", values.Map{
		"title":      "W3 Badges & Cards",
		"laneStatus": "review",
		"branch":     "feat/noun-presentation-badges-cards",
		"summary":    "Declarative presentations for 12 common nouns.",
		"repo":       "mtm-next",
	})
	g.add("question", "q1", values.Map{
		"prompt":       "Which card style should default?",
		"status":       "open",
		"questionKind": "decision",
		"task":         values.Ref{Kind: "task", ID: "root"},
		"answer":       "Use tailored with editorial/compact/classic opt-outs.",
	})
	g.add("setting", "cards.style", values.Map{
		"key":         "cards.style",
		"value":       "tailored",
		"description": "Card visual hierarchy style for collections and feeds.",
		"scopes":      []string{"cards", "rich"},
	})
	g.add("pr", "pr42", values.Map{
		"title":      "Add declarative noun presentations",
		"state":      "open",
		"checks":     "passing",
		"headBranch": "feat/noun-presentation-badges-cards",
		"url":        "https://github.com/ofam/mtm-next/pull/42",
		"repo":       "mtm-next",
		"author":     "alice",
		"draft":      true,
	})

	cases := []struct {
		kind        string
		id          string
		wantBadges  []string
		wantSub     string
		wantPreview string
		wantMeta    []string
	}{
		{
			kind: "task", id: "w3",
			wantBadges:  []string{"☐ Task", "active ▾", "P0 ▾", "★ Starred", "● For agent"},
			wantSub:     "↗ Rich UI Overhaul",
			wantPreview: "Multi-zone cards driven purely by declarative CardSpec.",
			wantMeta:    []string{"Repo: mtm-next", "Agent assignee: claude-opus", "Lanes 2"},
		},
		{
			kind: "pane", id: "p9",
			wantBadges:  []string{"▣ Pane", "running ▾", "claude-opus", "● Pinned"},
			wantSub:     "/proj/mtm-next",
			wantPreview: "claude --print",
			wantMeta:    []string{"PID: 4242"},
		},
		{
			kind: "lane", id: "l9",
			wantBadges:  []string{"≡ Lane", "review ▾"},
			wantSub:     "feat/noun-presentation-badges-cards",
			wantPreview: "Declarative presentations for 12 common nouns.",
			wantMeta:    []string{"Repo: mtm-next"},
		},
		{
			kind: "question", id: "q1",
			wantBadges:  []string{"? Question", "open ▾"},
			wantSub:     "↗ Rich UI Overhaul",
			wantPreview: "Use tailored with editorial/compact/classic opt-outs.",
		},
		{
			kind: "setting", id: "cards.style",
			wantBadges:  []string{"⚙ Setting", "tailored ▾"},
			wantPreview: "Card visual hierarchy style for collections and feeds.",
			wantMeta:    []string{"Scopes: cards, rich"},
		},
		{
			kind: "pr", id: "pr42",
			wantBadges:  []string{"⇅ Pull Request", "open ▾", "passing ▾", "● Draft"},
			wantSub:     "feat/noun-presentation-badges-cards",
			wantPreview: "https://github.com/ofam/mtm-next/pull/42",
			wantMeta:    []string{"Repo: mtm-next", "Author: alice"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			rec := load(t, g, tc.kind, tc.id)
			nav := values.NewNav(tc.kind, rec.AsSet())
			if tc.kind == "task" {
				nav = nav.WithRelationCounts(map[values.Ref][]values.ChoiceOption{
					rec.Ref(): {
						{Value: "document", Label: "Docs", Tone: "info", Count: 0},
						{Value: "lane", Label: "Lanes", Tone: "accent", Count: 2},
					},
				})
			}
			node, err := views.Build("cards", values.ViewInput{
				Nav: &nav,
				Params: values.Map{
					"id": "cards", "style": "tailored", "focused": true,
				},
			})
			if err != nil {
				t.Fatalf("buildCards(%s): %v", tc.kind, err)
			}
			if node.Gap == 0 {
				t.Fatalf("%s tailored cards gap = 0, want >= 1", tc.kind)
			}
			card := node.Children[0]
			if card.Kind != ochazukeui.KindCard || card.Facts["cardStyle"] != "tailored" {
				t.Fatalf("%s card = %+v, want tailored KindCard", tc.kind, card)
			}
			var gotBadges []string
			for _, b := range card.Badges {
				gotBadges = append(gotBadges, b.Text)
			}
			for _, want := range tc.wantBadges {
				if !slices.Contains(gotBadges, want) {
					t.Errorf("%s eyebrow badges = %v, missing %q", tc.kind, gotBadges, want)
				}
			}
			if tc.wantSub != "" {
				sub, ok := findNode(card, "cards/0/subtitle")
				if !ok || sub.Tone != "muted" || sub.Props["text"] != tc.wantSub {
					t.Errorf("%s subtitle = (%v, %+v), want muted %q", tc.kind, ok, sub, tc.wantSub)
				}
			}
			if tc.wantPreview != "" {
				prev, ok := findNode(card, "cards/0/preview")
				if !ok || prev.Props["text"] != tc.wantPreview || prev.Props["wrap"] != true {
					t.Errorf("%s preview = (%v, %+v), want wrapped %q", tc.kind, ok, prev, tc.wantPreview)
				}
			}
			if len(tc.wantMeta) > 0 {
				meta, ok := findNode(card, "cards/0/meta")
				if !ok {
					t.Fatalf("%s missing bottom meta strip", tc.kind)
				}
				metaText, _ := meta.Props["text"].(string)
				for _, want := range tc.wantMeta {
					if !strings.Contains(metaText, want) {
						t.Errorf("%s meta strip = %q, missing %q", tc.kind, metaText, want)
					}
				}
				if tc.kind == "task" && strings.Contains(metaText, "Docs 0") {
					t.Errorf("zero relation badge Docs 0 should be hidden by default: %q", metaText)
				}
			}
			// Render full frame to verify layout & drawing succeed cleanly.
			frame := renderPlain(t, node, card.ID, 100, 24)
			if !strings.Contains(frame, rec.HumanTitle()) {
				t.Fatalf("%s rendered card missing title %q:\n%s", tc.kind, rec.HumanTitle(), frame)
			}
		})
	}
}

func TestTailoredCardOptOutStylesAndZeroBadges(t *testing.T) {
	t.Parallel()

	g, views := tailoredFixture(t)
	g.add("task", "t9", values.Map{
		"title":       "Compare card styles",
		"workStatus":  "active",
		"priority":    "P1",
		"description": "Verify tailored, editorial, compact, and classic opt-outs.",
		"repo":        "mtm-next",
	})
	rec := load(t, g, "task", "t9")
	nav := values.NewNav("Tasks", rec.AsSet()).WithRelationCounts(map[values.Ref][]values.ChoiceOption{
		rec.Ref(): {{Value: "lane", Label: "Lanes", Tone: "info", Count: 0}},
	})

	// showZeroBadges=true exposes zero relation counts on tailored cards.
	withZeros, err := views.Build("cards", values.ViewInput{
		Nav: &nav, Params: values.Map{"id": "c", "cards.style": "tailored", "showZeroBadges": true, "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	meta, ok := findNode(withZeros, "c/0/meta")
	if !ok || !strings.Contains(meta.Props["text"].(string), "Lanes 0") {
		t.Fatalf("expected Lanes 0 when showZeroBadges=true, got %+v", meta)
	}

	// Compact opt-out renders a single-line focusable KindText.
	compact, err := views.Build("cards", values.ViewInput{
		Nav: &nav, Params: values.Map{"id": "c", "style": "compact", "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if compact.Children[0].Kind != ochazukeui.KindText || compact.Children[0].Box.FixedH != 1 || compact.Gap != 0 {
		t.Fatalf("compact opt-out = %+v", compact.Children[0])
	}

	// Editorial opt-out keeps summary prop and rounded card border.
	editorial, err := views.Build("cards", values.ViewInput{
		Nav: &nav, Params: values.Map{"id": "c", "style": "editorial", "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if editorial.Children[0].Props["summary"] == "" || editorial.Children[0].Facts["cardStyle"] == "tailored" {
		t.Fatalf("editorial opt-out = %+v", editorial.Children[0])
	}

	// Classic opt-out renders traditional [ Label ] value rows when expanded.
	classic, err := views.Build("cards", values.ViewInput{
		Nav: &nav, Params: values.Map{"id": "c", "style": "classic", "columns": []string{"workStatus", "repo"}, "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(classic.Children[0].Children) != 2 || classic.Children[0].Children[0].Kind != ochazukeui.KindHStack {
		t.Fatalf("classic opt-out children = %+v", classic.Children[0].Children)
	}
}

func TestPickerColorfulChoiceBadgesAndRefPresentations(t *testing.T) {
	t.Parallel()

	g, views := tailoredFixture(t)

	// 1. Choice option records render colorful value badges using explicit or semantic tone.
	optSet := values.NewRecordSet([]values.Record{
		values.NewRecord(values.Ref{Kind: "item", ID: "0"}, values.Schema{}, values.Map{"title": "Active", "value": "active", "tone": "state.working"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "item", ID: "1"}, values.Schema{}, values.Map{"title": "P0", "value": "P0"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "item", ID: "2"}, values.Schema{}, values.Map{"title": "Blocked", "value": "blocked"}, nil, nil),
	}, nil)
	optNav := values.NewNav("Status", optSet)
	optNav = optNav.WithFilter(values.FilterSpec{Query: "P0"})
	node, err := views.Build("picker", values.ViewInput{
		Nav:    &optNav,
		Params: values.Map{"id": "pk", "mode": "picker-search", "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	filterBar, ok := findNode(node, "pk/filter")
	if !ok || !strings.Contains(filterBar.Props["text"].(string), "FILTER") || !strings.Contains(filterBar.Props["text"].(string), "P0▏") {
		t.Fatalf("picker live filter prompt = (%v, %+v)", ok, filterBar)
	}
	table, ok := findNode(node, "pk")
	if !ok {
		t.Fatal("missing picker table")
	}
	rows := table.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 1 {
		t.Fatalf("filtered option rows = %d, want 1", len(rows))
	}
	runs, ok := rows[0].Cells[0].([]ochazukeui.InlineRun)
	if !ok || len(runs) != 1 || runs[0].Kind != "badge" || runs[0].Tone != "error" {
		t.Fatalf("option P0 cell = %#v, want error badge InlineRun", rows[0].Cells[0])
	}

	// Unfiltered explicit tone check.
	allNav := values.NewNav("Status", optSet)
	allNode, err := views.Build("picker", values.ViewInput{
		Nav:    &allNav,
		Params: values.Map{"id": "pk", "autoFilter": true, "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	allTable, ok := findNode(allNode, "pk")
	if !ok {
		t.Fatal("autoFilter single picker missing table")
	}
	allRows := allTable.Props["rows"].([]ochazukeui.TableRowSpec)
	activeRuns, ok := allRows[0].Cells[0].([]ochazukeui.InlineRun)
	if !ok || len(activeRuns) != 1 || activeRuns[0].Kind != "badge" || activeRuns[0].Tone != "state.working" {
		t.Fatalf("explicit choice tone cell = %#v, want state.working badge", allRows[0].Cells[0])
	}

	// 2. Reference picker records with NounPresentation render icon + label + colorful eyebrow badges.
	g.add("task", "ref1", values.Map{"title": "Fix login", "workStatus": "blocked", "priority": "P0"})
	refRec := load(t, g, "task", "ref1")
	refNav := values.NewNav("Parent", refRec.AsSet())
	refNode, err := views.Build("picker", values.ViewInput{
		Nav:    &refNav,
		Params: values.Map{"id": "refpk", "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	refRows := refNode.Props["rows"].([]ochazukeui.TableRowSpec)
	refRuns, ok := refRows[0].Cells[0].([]ochazukeui.InlineRun)
	if !ok || len(refRuns) < 4 {
		t.Fatalf("reference picker cell = %#v, want icon + title + eyebrow badges", refRows[0].Cells[0])
	}
	if !strings.Contains(refRuns[0].Text, "☐") || refRuns[1].Text != "Fix login" {
		t.Fatalf("reference picker runs = %+v", refRuns)
	}
}
