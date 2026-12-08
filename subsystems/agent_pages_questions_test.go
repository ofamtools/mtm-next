package subsystems_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func openAgentRecord(t *testing.T, p *subsystems.Prototype, rec values.Record) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: rec.Kind()}})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	for range collectionRegion(t, screen).Nav().Items().Len() {
		selected, _ := collectionRegion(t, screen).Selected()
		if selected.Ref() == rec.Ref() {
			next := listKeys(t, p, screen, "m", "enter")
			if len(next.Notifications()) > 0 {
				t.Logf("open notifications: %+v", next.Notifications())
			}
			return next
		}
		screen = listKeys(t, p, screen, "j")
	}
	t.Fatal("record missing from index")
	return screen
}

func agentPageText(t *testing.T, p *subsystems.Prototype, screen values.Screen) string {
	t.Helper()
	tree := p.UI().Project(screen)
	if warnings := tree.Warnings(); len(warnings) != 0 {
		t.Fatalf("projection warnings: %v", warnings)
	}
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 70}})
	if err != nil {
		t.Fatal(err)
	}
	return rendering.StripEscapes(frame.String())
}

func assertAgentMarkdown(t *testing.T, p *subsystems.Prototype, screen values.Screen, texts ...string) {
	t.Helper()
	var all strings.Builder
	for _, n := range p.UI().Project(screen).Nodes() {
		if n.Kind == "markdown" {
			all.WriteString(values.Args(n.Props).String("markdown", ""))
		}
	}
	for _, text := range texts {
		if !strings.Contains(all.String(), text) {
			t.Fatalf("Markdown missing %q: %s", text, all.String())
		}
	}
}

func TestAgentStoredPages(t *testing.T) {
	for _, field := range []string{"markdown", "body"} {
		t.Run(field, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			rec := mustCreate(t, p.Records(), "ui.page", values.Map{"title": "Agent report", "summary": "A useful summary", field: "## Results\n\n**Verified content**"})
			screen := openAgentRecord(t, p, rec)
			if screen.ActiveRoute().View != "ui_page" {
				t.Fatalf("default route = %s", screen.ActiveRoute().View)
			}
			assertAgentMarkdown(t, p, screen, "Agent report", "A useful summary", "## Results", "**Verified content**")
			if text := agentPageText(t, p, screen); !strings.Contains(text, "Verified content") {
				t.Fatalf("missing rendered content: %s", text)
			}
			for _, check := range []struct{ key, view string }{{"e", "edit"}, {"S", "show"}} {
				inspected := listKeys(t, p, screen, check.key)
				if inspected.ActiveRoute().View != check.view || *inspected.ActiveRoute().Ref != rec.Ref() {
					t.Fatalf("%s opened %+v", check.key, inspected.ActiveRoute())
				}
				text := agentPageText(t, p, inspected)
				lower := strings.ToLower(text)
				for _, prop := range []string{"id", "created", field} {
					if !strings.Contains(lower, prop) {
						t.Fatalf("%s omitted %s: %s", check.view, prop, text)
					}
				}
			}
		})
	}
	t.Run("root", func(t *testing.T) {
		_, p := openPrototypeStore(t)
		root := values.Map{"id": "authored-root", "kind": "vstack", "children": []values.Map{{"id": "authored-text", "kind": "text", "props": values.Map{"text": "Stored tree content"}}, {"id": "authored-markdown", "kind": "markdown", "props": values.Map{"markdown": "**Nested Markdown**"}}}}
		for _, encoded := range []bool{false, true} {
			var value any = root
			if encoded {
				raw, _ := json.Marshal(root)
				value = string(raw)
			}
			rec := mustCreate(t, p.Records(), "ui.page", values.Map{"title": "Authored tree", "root": value})
			screen := openAgentRecord(t, p, rec)
			found := false
			for _, n := range p.UI().Project(screen).Nodes() {
				if n.ID == "authored-root" && n.Kind == "vstack" && len(n.Children) == 2 {
					found = true
				}
			}
			if !found {
				t.Fatal("authored ViewNode tree was not preserved")
			}
			assertAgentMarkdown(t, p, screen, "**Nested Markdown**")
			if text := agentPageText(t, p, screen); !strings.Contains(text, "Stored tree content") {
				t.Fatalf("stored tree not painted: %s", text)
			}
		}
	})
	t.Run("fallback", func(t *testing.T) {
		_, p := openPrototypeStore(t)
		for _, root := range []any{nil, "invalid JSON"} {
			rec := mustCreate(t, p.Records(), "ui.page", values.Map{"title": "Inspect properties", "root": root, "extra": "Visible extra property"})
			screen := openAgentRecord(t, p, rec)
			if text := agentPageText(t, p, screen); !strings.Contains(text, "Visible extra property") {
				t.Fatalf("Show fallback missing: %s", text)
			}
		}
	})
}

func TestAgentContentViewOptOuts(t *testing.T) {
	for _, kind := range []string{"ui.page", "question", "document"} {
		t.Run(kind, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			setting := "uiPage.view"
			fields := values.Map{"title": "Rendered title", "markdown": "Rendered Markdown", "extra": "All properties"}
			if kind == "question" {
				setting = "question.view"
				fields = values.Map{"prompt": "Readable question", "choices": []string{"First"}, "extra": "All properties"}
			}
			if kind == "document" {
				setting = "document.view"
			}
			rec := mustCreate(t, p.Records(), kind, fields)
			pref, err := p.Config().Load(values.Ref{Kind: "setting", ID: setting})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = pref.Set("value", "show"); err != nil {
				t.Fatal(err)
			}
			screen := openAgentRecord(t, p, rec)
			if screen.ActiveRoute().View != "show" {
				t.Fatalf("opt out route: %+v", screen.ActiveRoute())
			}
			if text := agentPageText(t, p, screen); !strings.Contains(text, "All properties") {
				t.Fatalf("opt out missing properties: %s", text)
			}
		})
	}
}

func TestAgentQuestionAnswerChoices(t *testing.T) {
	for index, choices := range []any{[]string{"first", "second"}, []values.Map{{"id": "first", "label": "First choice", "description": "Fast option"}, {"id": "second", "label": "Second choice", "description": "Careful option"}}, `[{"id":"first","label":"First choice","description":"Fast option"}]`, `["first","second"]`} {
		t.Run("choices", func(t *testing.T) {
			store, p := openPrototypeStore(t)
			pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Asking agent"})
			rec := mustCreate(t, p.Records(), "question", values.Map{"prompt": "Choose a plan", "details": "**Decision context**", "questionKind": "decision", "choices": choices, "pane": pane.Ref()})
			screen := openAgentRecord(t, p, rec)
			if screen.ActiveRoute().View != "question" {
				t.Fatalf("question route: %+v", screen.ActiveRoute())
			}
			assertAgentMarkdown(t, p, screen, "Choose a plan", "**Decision context**", "decision", "open")
			rows := collectionRegion(t, screen).Nav().Items()
			first, _ := rows.First()
			if first.Title() == "" || !strings.Contains(agentPageText(t, p, screen), "Custom answer") {
				t.Fatal("choices are missing labels or custom option")
			}
			for _, key := range []string{"e", "S"} {
				inspected := listKeys(t, p, screen, key)
				if inspected.ActiveRoute().Ref == nil || *inspected.ActiveRoute().Ref != rec.Ref() {
					t.Fatalf("%s did not inspect parent question: %+v", key, inspected.ActiveRoute())
				}
			}
			painted := agentPageText(t, p, screen)
			for _, choice := range rows.Items() {
				for _, text := range []string{choice.Title(), choice.Field("description").DisplayText()} {
					if text != "" && !strings.Contains(painted, text) {
						t.Fatalf("choice text %q missing: %s", text, painted)
					}
				}
			}
			answer := "first"
			if index == 1 {
				screen = listKeys(t, p, screen, "j")
				answer = "second"
			}
			screen = listKeys(t, p, screen, "enter")
			assertQuestionSaved(t, p, rec.Ref(), answer)
			assertAgentMarkdown(t, p, screen, answer, "answered")
			inbox, err := p.Messaging().Inbox(pane.Ref().ID, true)
			if err != nil || inbox.Len() != 1 {
				t.Fatalf("answer notification count %d: %v", inbox.Len(), err)
			}
			mail, _ := inbox.First()
			if !strings.Contains(mail.Field("body").DisplayText(), answer) {
				t.Fatal("notification omitted answer")
			}
			reopened, err := data.Open(store.DBPath())
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			assertQuestionSaved(t, subsystems.NewPrototype(reopened, nil), rec.Ref(), answer)
		})
	}
}

func assertQuestionSaved(t *testing.T, p *subsystems.Prototype, ref values.Ref, answer string) {
	t.Helper()
	rec, err := p.Records().Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Field("answer").DisplayText() != answer || rec.Field("status").DisplayText() != "answered" {
		t.Fatalf("answer not saved: %+v", rec.Raw())
	}
	if _, err := time.Parse(time.RFC3339, rec.Field("answeredAt").DisplayText()); err != nil {
		t.Fatal(err)
	}
}

func TestAgentQuestionCustomAndQA(t *testing.T) {
	for _, key := range []string{"enter", "a", "i"} {
		t.Run(key, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			rec := mustCreate(t, p.Records(), "question", values.Map{"prompt": "What next?", "questionKind": "decision", "choices": []string{"Proceed"}})
			screen := openAgentRecord(t, p, rec)
			if key == "enter" {
				screen = listKeys(t, p, screen, "G")
			}
			screen = fillCanvasInput(t, p, screen, key, "Use a custom plan")
			assertQuestionSaved(t, p, rec.Ref(), "Use a custom plan")
			assertAgentMarkdown(t, p, screen, "Use a custom plan")
		})
	}
	t.Run("qa", func(t *testing.T) {
		_, p := openPrototypeStore(t)
		rec := mustCreate(t, p.Records(), "question", values.Map{"prompt": "What changed?", "questionKind": "qa", "status": "answered", "answer": "## Changes\n\n- **Rich pages**\n- Interactive answers"})
		screen := openAgentRecord(t, p, rec)
		assertAgentMarkdown(t, p, screen, "What changed?", "## Changes", "**Rich pages**", "Interactive answers", "qa", "answered")
		if text := agentPageText(t, p, screen); !strings.Contains(text, "Rich pages") {
			t.Fatalf("QA not rendered: %s", text)
		}
	})
	t.Run("pane relation", func(t *testing.T) {
		_, p := openPrototypeStore(t)
		pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Linked agent"})
		rec := mustCreate(t, p.Records(), "question", values.Map{"prompt": "Linked question?", "choices": []string{"Proceed"}})
		if _, err := rec.Relate("asked-by", pane.Ref()); err != nil {
			t.Fatal(err)
		}
		screen := openAgentRecord(t, p, rec)
		listKeys(t, p, screen, "enter")
		inbox, err := p.Messaging().Inbox(pane.Ref().ID, true)
		if err != nil || inbox.Len() != 1 {
			t.Fatalf("related pane notification: %d %v", inbox.Len(), err)
		}
	})
}

func TestAgentStoredPageScrollAndFilter(t *testing.T) {
	_, p := openPrototypeStore(t)
	rec := mustCreate(t, p.Records(), "ui.page", values.Map{"title": "Long report", "markdown": strings.Repeat("Visible paragraph\n\n", 80)})
	screen := openAgentRecord(t, p, rec)
	screen = listKeys(t, p, screen, "G")
	if collectionRegion(t, screen).MarkdownWindow().Offset == 0 {
		t.Fatal("stored page did not scroll")
	}
	screen = listKeys(t, p, screen, "/")
	if _, ok := collectionRegion(t, screen).Input(); !ok {
		t.Fatal("stored page filter did not open")
	}
	screen = prototypeKey(t, p, screen, "paste", "no-such-content")
	screen = listKeys(t, p, screen, "enter")
	if text := agentPageText(t, p, screen); !strings.Contains(text, "No matching content.") {
		t.Fatalf("filter did not apply: %s", text)
	}
	screen = listKeys(t, p, screen, "g", "F")
	assertAgentMarkdown(t, p, screen, "Visible paragraph")
}

func TestAgentConfiguredDefaultRoute(t *testing.T) {
	_, p := openPrototypeStore(t)
	rec := mustCreate(t, p.Records(), "note", values.Map{"title": "User-defined route", "body": "**Custom template content**"})
	_, err := p.Config().Create("route", values.Map{"path": "note.authored", "subjectKind": "note", "name": "authored", "pageTemplate": "ui_page", "isDefault": true, "priority": 1})
	if err != nil {
		t.Fatal(err)
	}
	screen := openAgentRecord(t, p, rec)
	if screen.ActiveRoute().View != "ui_page" {
		t.Fatalf("configured route ignored: %+v", screen.ActiveRoute())
	}
	assertAgentMarkdown(t, p, screen, "**Custom template content**")
}

func TestAgentPagePreviewsAndInnerTabs(t *testing.T) {
	for _, kind := range []string{"ui.page", "question", "document"} {
		t.Run(kind, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "index.splitDetail"}), "value", true)
			fields := values.Map{"title": "Preview content", "body": "**Readable body**"}
			want := "document"
			if kind == "ui.page" {
				want = "ui_page"
				fields["root"] = values.Map{"kind": "markdown", "props": values.Map{"markdown": "**Readable body**"}}
			}
			if kind == "question" {
				want = "question"
				fields = values.Map{"prompt": "Preview decision", "details": "**Readable body**", "choices": []string{"Proceed"}, "questionKind": "decision"}
			}
			rec := mustCreate(t, p.Records(), kind, fields)
			page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: kind}})
			if err != nil {
				t.Fatal(err)
			}
			host := page.Regions()[1]
			child, ok := host.InnerTabs().ActivePage()
			if !ok || child.Route().View != want {
				t.Fatalf("preview route: %+v, mounted=%v", child.Route(), ok)
			}
			screen := p.UI().Mount(page)
			assertAgentMarkdown(t, p, screen, "**Readable body**")
			agentPageText(t, p, screen)
			if kind == "question" {
				screen = p.UI().Mount(page.Focus(host.ID()))
				screen = listKeys(t, p, screen, "enter")
				assertQuestionSaved(t, p, rec.Ref(), "Proceed")
				assertAgentMarkdown(t, p, screen, "answered", "Proceed")
			}
			_, err = p.Config().Create("page", values.Map{"id": "agent-host", "regions": []values.Map{
				{"id": "records", "kind": "list", "viewKey": "table", "tabTarget": "host", "source": values.Map{"from": "query", "kind": kind}},
				{"id": "host", "kind": "detail", "innerTabs": true},
			}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Catalog().ForNoun("list").Bind(values.BindingRule{Mode: "browse", Keys: []string{"o"}, Verb: "region.openTab"})
			if err != nil {
				t.Fatal(err)
			}
			page, err = p.UI().Open(values.Route{View: "agent-host"})
			if err != nil {
				t.Fatal(err)
			}
			screen = listKeys(t, p, p.UI().Mount(page), "o")
			child, ok = screen.Top().Page().Regions()[1].InnerTabs().ActivePage()
			if !ok || child.Route().View != want {
				t.Fatalf("inner tab route: %+v, mounted=%v; toasts=%+v", child.Route(), ok, screen.Notifications())
			}
			assertAgentMarkdown(t, p, screen, "**Readable body**")
			pref, err := p.Config().Load(values.Ref{Kind: "setting", ID: "index.preview"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = pref.Set("value", "show"); err != nil {
				t.Fatal(err)
			}
			page, err = p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: kind}})
			if err != nil {
				t.Fatal(err)
			}
			if page.Regions()[1].HasInnerTabs() {
				t.Fatal("Show preview opt-out still mounted the routed page")
			}
		})
	}
}
