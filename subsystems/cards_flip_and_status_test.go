package subsystems_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestWorkNounCardsWithCollectionColumns(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	registry := ui.NewViewRegistry(ui.NewDecoratorRegistry())
	for _, kind := range []string{"task", "lane", "pane", "document", "context", "question", "command", "note", "checklist", "attachment", "artifact", "ui.page", "example"} {
		t.Run(kind, func(t *testing.T) {
			pres := p.Config().Presentation(kind)
			rec := values.NewRecord(values.Ref{Kind: kind, ID: "one"}, values.Schema{
				Kind: kind, SummaryField: "title", Presentation: pres,
			}, values.Map{"title": "Card", "extra": "Fallback metadata"}, nil, nil)
			nav := values.NewNav(kind, values.NewRecordSet([]values.Record{rec}, nil))
			params := values.Map{"columns": []string{"title", "extra"}}
			for _, adapter := range []string{"cards", "rich"} {
				node, err := registry.Build(adapter, values.ViewInput{Nav: &nav, Params: params})
				if err != nil {
					t.Fatal(err)
				}
				if adapter == "rich" {
					node = node.Children[1]
				}
				card := node.Children[0]
				if card.Facts["cardFace"] != "Front" || len(card.Children) == 0 {
					t.Fatalf("%s produced no structured front: %+v", adapter, card)
				}
				if kind != "example" && (pres == nil || card.Props["cardAccent"] != "noun."+kind) {
					t.Fatalf("%s missing noun presentation: %+v", adapter, card.Props)
				}
			}
		})
	}
}

func TestWorkNounCardsInWorkAndProjectTabs(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	project := createPortalRecord(t, p, "project", values.Map{"title": "Project tab", "starStatus": "starred"})
	task := createPortalRecord(t, p, "task", values.Map{"title": "Project task", "project": project.Ref()})
	setSetting(t, p, "work.view", "cards")
	for _, view := range []string{"work", "project-live"} {
		page, err := p.UI().Open(project.Route(view))
		if err != nil {
			t.Fatal(err)
		}
		host := values.NewRegion(values.RegionSpec{ID: "host", Kind: values.RegionDetail, InnerTabs: true}).
			WithInnerTabs(values.NewTabBar([]values.Page{page}, 0))
		screen := p.UI().Mount(values.NewPage(values.PageSpec{ID: "cards-host", Regions: []values.Region{host}}))
		var card, flag bool
		for _, node := range p.UI().Project(screen).Nodes() {
			card = card || node.Kind == "card" && node.Ref != nil && node.Ref.ID == task.Ref().ID &&
				node.Props["cardAccent"] == "noun.task"
			if strings.HasSuffix(node.ID, "/inner-tabs") {
				runs := cardStatusTestRuns(t, node.Props["runs"])
				for _, run := range runs {
					flag = flag || run.Tone == "status.flag.starred"
				}
			}
		}
		if !card || view == "project-live" && !flag {
			t.Errorf("%s inner tab: kind-specific card=%v, styled flag=%v", view, card, flag)
		}
	}
}

type cardRelationReader struct {
	values.GraphReader
}

func (cardRelationReader) Relations(values.Ref) ([]values.RelativeRelation, error) {
	return []values.RelativeRelation{
		{Direction: "out", Kind: "links", Target: values.Ref{Kind: "note", ID: "outgoing"}, Position: 2, Meta: values.Map{"weight": 3}},
		{Direction: "in", Kind: "tracks", Target: values.Ref{Kind: "lane", ID: "incoming"}, Position: 1},
	}, nil
}

func TestCardsFlipPresentsAllPropertiesAndEdges(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	registry := ui.NewViewRegistry(ui.NewDecoratorRegistry())
	for _, kind := range []string{"task", "example"} {
		t.Run(kind, func(t *testing.T) {
			rec := values.NewRecord(values.Ref{Kind: kind, ID: "one"}, values.Schema{
				Kind: kind, SummaryField: "title", Presentation: p.Config().Presentation(kind),
				Fields: []values.Field{{Name: "title"}, {Name: "defaultDir"}, {Name: "unset"}},
			}, values.Map{"title": "Anchor", "defaultDir": "/tmp/project", "extensionField": []any{"one", 2}}, cardRelationReader{}, nil)
			nav := values.NewNav(kind, values.NewRecordSet([]values.Record{rec}, nil)).WithCardPage(rec.Ref(), 1)
			in := values.ViewInput{Nav: &nav, Params: values.Map{"cardLines": 1, "customTemplates": false, "cardBackHideEmpty": false}}
			root, err := registry.Build("cards", in)
			if err != nil {
				t.Fatal(err)
			}
			card := root.Children[0]
			if card.Facts["cardFace"] != "Back" || card.Title != "Anchor" {
				t.Fatalf("flipped card lost its face or anchor: %+v", card)
			}
			var lines []string
			for _, child := range card.Children {
				lines = append(lines, strings.Join(strings.Fields(fmt.Sprint(child.Props["text"])), " "))
			}
			for _, want := range []string{"title: Anchor", "defaultDir: /tmp/project", "unset: —", `extensionField: ["one",2]`, `out links: note:outgoing (position 2) {"weight":3}`, "in tracks: lane:incoming (position 1)"} {
				if !strings.Contains(strings.Join(lines, "\n"), want) {
					t.Errorf("back face missing %q: %v", want, lines)
				}
			}
		})
	}
}

func TestCardsAndShowLabelIncomingHierarchyEdges(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	views := ui.NewViewRegistry(nil)
	for _, tc := range []struct{ noun, edge string }{{"lane", "parentLane"}, {"task", "parent"}} {
		t.Run(tc.noun, func(t *testing.T) {
			parent := createPortalRecord(t, p, tc.noun, values.Map{"title": "Parent"})
			child := createPortalRecord(t, p, tc.noun, values.Map{"title": "Child"})
			if _, err := child.Relate(tc.edge, parent.Ref()); err != nil {
				t.Fatal(err)
			}
			label := "← " + tc.edge + " (children)"
			nav := values.NewNav("Parent", parent.AsSet()).WithCardPage(parent.Ref(), 1)
			input := values.ViewInput{Record: &parent, Nav: &nav, Params: values.Map{"width": 150}}
			for _, view := range []string{"cards", "show"} {
				node, err := views.Build(view, input)
				if err != nil {
					t.Fatal(err)
				}
				body, err := json.Marshal(node)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(body), label) || !strings.Contains(string(body), child.Ref().String()) {
					t.Fatalf("%s must display the child and true edge kind %q", view, label)
				}
			}
		})
	}
}

func mountCardStatusPage(t *testing.T, p *subsystems.Prototype, route values.Route) values.Screen {
	t.Helper()
	page, err := p.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func TestCardsFlipFromEverywhereAndOptOut(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	rec := createPortalRecord(t, p, "task", values.Map{"title": "Flip this", "workStatus": "todo"})
	note := createPortalRecord(t, p, "note", values.Map{"title": "Evidence"})
	if _, err := note.Relate("about", rec.Ref()); err != nil {
		t.Fatal(err)
	}
	setSetting(t, p, "panes.collectionView", "cards")
	route := values.Route{View: "panes_collection", Params: values.Map{"kind": "task"}}
	for _, enabled := range []bool{true, false} {
		setSetting(t, p, "cards.flipEnabled", enabled)
		s := mountCardStatusPage(t, p, route)
		s = prototypeKey(t, p, s, "f", "f")
		r, _ := s.Top().Page().FocusedRegion()
		if flipped := r.Nav().CardPage(rec.Ref()) != 0; flipped != enabled {
			t.Fatalf("flipEnabled=%v, flipped=%v", enabled, flipped)
		}
		if enabled {
			var related bool
			for _, node := range p.UI().Project(s).Nodes() {
				text := strings.Join(strings.Fields(fmt.Sprint(node.Props["text"])), " ")
				related = related || strings.Contains(text, "incoming about: "+note.Ref().String())
			}
			if !related {
				t.Fatal("Everywhere card lost the store's relation")
			}
			s = prototypeKey(t, p, s, "ctrl+e", "")
			r, _ = s.Top().Page().FocusedRegion()
			if r.Nav().CardScrollLine(rec.Ref()) != 1 {
				t.Fatal("scroll did not move through the selected back face")
			}
		}
	}
}

func TestStatusGlyphsEverywhereAndFlagOptOuts(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	for _, tc := range []struct {
		kind, field, value, glyph string
	}{
		{"task", "workStatus", "in_progress", "▶"},
		{"lane", "laneStatus", "review", "◈"},
		{"question", "status", "open", "○"},
		{"pane", "runStatus", "running", "▶"},
	} {
		createPortalRecord(t, p, tc.kind, values.Map{"title": tc.kind + " fixture", tc.field: tc.value})
		for _, adapter := range []string{"tree", "table", "cards"} {
			setSetting(t, p, "panes.collectionView", adapter)
			route := values.Route{View: "panes_collection", Params: values.Map{"kind": tc.kind}}
			for _, enabled := range []bool{true, false} {
				setSetting(t, p, "panes.everywhereStatusStyling", enabled)
				s := mountCardStatusPage(t, p, route)
				want := "status." + tc.kind + "." + tc.value
				found := false
				for _, node := range p.UI().Project(s).Nodes() {
					data, err := json.Marshal(node)
					if err != nil {
						t.Fatal(err)
					}
					text := string(data)
					found = found || strings.Contains(text, `"tone":"`+want+`"`) && strings.Contains(text, tc.glyph+" "+tc.value)
				}
				if found != enabled {
					t.Errorf("%s %s, status setting %v, found %v", tc.kind, adapter, enabled, found)
				}
			}
		}
	}

	createPortalRecord(t, p, "task", values.Map{
		"title": "Flagged", "pinStatus": "pinned", "markStatus": "marked", "starStatus": "starred",
	})
	setSetting(t, p, "panes.collectionView", "cards")
	route := values.Route{View: "panes_collection", Params: values.Map{"kind": "task"}}
	for _, enabled := range []bool{true, false} {
		setSetting(t, p, "ui.distinctFlagStyling", enabled)
		s := mountCardStatusPage(t, p, route)
		found := map[string]string{}
		for _, node := range p.UI().Project(s).Nodes() {
			if node.Title == "Flagged" {
				runs := cardStatusTestRuns(t, node.Props["titleRuns"])
				for _, run := range runs {
					found[run.Tone] = strings.TrimSpace(run.Label)
				}
			}
		}
		for value, glyph := range map[string]string{"pinned": "⚑", "marked": "✓", "starred": "★"} {
			style := "status.flag." + value
			if got, ok := found[style]; ok != enabled || enabled && got != glyph {
				t.Errorf("flag styling=%v: %s = %q", enabled, value, got)
			}
		}
	}
}

type cardStatusRun struct {
	Tone, Label string
}

func cardStatusTestRuns(t *testing.T, raw any) []cardStatusRun {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var runs []cardStatusRun
	if err := json.Unmarshal(data, &runs); err != nil {
		t.Fatal(err)
	}
	return runs
}

func TestStatusThemesUseDistinctBoldFlagColors(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	for _, name := range []string{"default", "paper-ink", "abyssal-teal"} {
		theme := p.Rendering().Resolve(name)
		seen := map[string]bool{}
		for _, token := range []string{"status.flag.pinned", "status.flag.marked", "status.flag.starred", "status.task.in_progress", "status.lane.review"} {
			tone := theme.Tone(token)
			if !tone.Bold || tone.Fg == "" {
				t.Errorf("%s %s lost bold or color: %+v", name, token, tone)
			}
			if strings.HasPrefix(token, "status.flag.") {
				if seen[theme.Color(tone.Fg)] {
					t.Errorf("%s %s shares a flag color", name, token)
				}
				seen[theme.Color(tone.Fg)] = true
			}
		}
	}
}
