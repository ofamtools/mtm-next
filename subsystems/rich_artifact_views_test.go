package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func openRichArtifact(t *testing.T, p *subsystems.Prototype, rec values.Record, view string) values.Screen {
	t.Helper()
	route, err := p.Config().DefaultRoute(rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if route.View != view || route.Ref == nil || *route.Ref != rec.Ref() {
		t.Fatalf("default route = %+v, want %s for %s", route, view, rec.Ref())
	}
	page, err := p.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func artifactFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertArtifactProperties(t *testing.T, p *subsystems.Prototype, screen values.Screen, rec values.Record) {
	t.Helper()
	node := detailsShowNode(t, p, screen)
	names := values.Args(node.Props).Strings("fieldNames")
	for _, field := range rec.Fields() {
		if !slices.Contains(names, field.Name) {
			t.Errorf("%s omitted %s", rec.Ref(), field.Name)
		}
	}
}

func TestRichArtifactRoutesPropertiesAndOptOuts(t *testing.T) {
	for _, tc := range []struct{ kind, view string }{{"lane", "lane"}, {"document", "document"}, {"context", "context_item"}, {"note", "note"}} {
		t.Run(tc.kind, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			rec := mustCreate(t, p.Records(), tc.kind, values.Map{
				"title": "Readable artifact", "summary": "**Overview**", "body": "## Artifact content",
				"content": "Content fallback", "extraProperty": "Always editable", "contextKind": "url", "value": "https://example.test/reference",
			})
			screen := openRichArtifact(t, p, rec, tc.view)
			if text := agentPageText(t, p, screen); !strings.Contains(text, "Readable artifact") || strings.Contains(text, "extraProperty") {
				t.Fatalf("not a rich overview: %s", text)
			}
			show := listKeys(t, p, screen, "S")
			if show.ActiveRoute().View != "show" || show.ActiveRoute().Ref == nil || *show.ActiveRoute().Ref != rec.Ref() {
				t.Fatalf("S opened %+v", show.ActiveRoute())
			}
			assertArtifactProperties(t, p, show, rec)
			modal := listKeys(t, p, screen, "g", "i")
			if modal.Top().Z() != 1 || modal.ActiveRoute().View != "details_modal" {
				t.Fatalf("g i opened %+v at z%d", modal.ActiveRoute(), modal.Top().Z())
			}
			context, _ := modal.Top().Page().FocusedRegion()
			index := slices.IndexFunc(context.Nav().Items().Items(), func(r values.Record) bool { return r.Ref() == rec.Ref() })
			if index < 0 {
				t.Fatalf("%s missing from Details context", rec.Ref())
			}
			for range index {
				modal = listKeys(t, p, modal, "j")
			}
			assertArtifactProperties(t, p, modal, rec)
			// Both routes use the same editable property presenter, including extras.
			show = detailsField(t, p, show, "extraProperty")
			show = detailsKey(t, p, show, "e", "")
			show = detailsKey(t, p, show, "ctrl+u", "")
			show = detailsKey(t, p, show, "paste", "Edited artifact property")
			show = detailsKey(t, p, show, "enter", "")
			if fresh := mustTurnNavLoad(t, p, rec.Ref()); fresh.Field("extraProperty").DisplayText() != "Edited artifact property" {
				t.Fatal("Show property edit was not saved")
			}
			setting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: tc.kind + ".view"})
			if setting.Field("value").DisplayText() != "rich" {
				t.Fatal("rich is not the default setting")
			}
			mustSet(t, setting, "value", "show")
			assertArtifactProperties(t, p, openRichArtifact(t, p, rec, "show"), rec)
			mustSet(t, setting, "value", "rich")
			openRichArtifact(t, p, rec, tc.view)
		})
	}
}

func TestRichArtifactLanePortalAndRelations(t *testing.T) {
	f := seedTurnNav(t)
	lane := f.items[3]
	for key, value := range (values.Map{"laneStatus": "review", "repo": "mtm-next", "branch": "feat/rich", "headCommit": "abc123", "summary": "## Delivered\n\n**Readable summary**", "description": "- Linked implementation"}) {
		mustSet(t, lane, key, value)
	}
	lane = mustTurnNavLoad(t, f.proto, lane.Ref())
	for _, related := range []values.Record{f.pane, f.project} {
		if _, err := lane.Relate("claim", related.Ref()); err != nil {
			t.Fatal(err)
		}
	}
	task := mustCreate(t, f.proto.Records(), "task", values.Map{"title": "Implementation task"})
	if _, err := lane.Relate("track", task.Ref()); err != nil {
		t.Fatal(err)
	}
	screen := openRichArtifact(t, f.proto, lane, "lane")
	assertAgentMarkdown(t, f.proto, screen, "## Delivered", "**Readable summary**", "Linked implementation")
	text := agentPageText(t, f.proto, screen)
	for _, want := range []string{"review", "mtm-next", "feat/rich", "abc123", "Design doc", "Implementation task"} {
		if !strings.Contains(text, want) {
			t.Errorf("lane missing %q: %s", want, text)
		}
	}
	links := screen.Top().Page().Regions()[1]
	for _, ref := range []values.Ref{f.items[1].Ref(), f.pane.Ref(), task.Ref()} {
		if !slices.Contains(portalRefs(links.Nav().Items().Items()), ref) {
			t.Errorf("lane lacks linked %s", ref)
		}
	}
	// From row mode, Enter on a linked dossier uses its configured default route.
	screen = f.proto.UI().Mount(screen.Top().Page().Focus(links.ID()))
	screen = listKeys(t, f.proto, screen, "m", "enter")
	if screen.ActiveRoute().View != "document" || *screen.ActiveRoute().Ref != f.items[1].Ref() {
		t.Fatalf("dossier opened %+v", screen.ActiveRoute())
	}
	// The same routes are used when opening artifacts from Portal's turn nav.
	file := artifactFile(t, "portal.md", "## Portal file\n\nFull local document")
	mustSet(t, f.items[1], "body", "")
	mustSet(t, f.items[1], "path", file)
	mustSet(t, f.items[4], "path", file)
	note := mustCreate(t, f.proto.Records(), "note", values.Map{"title": "Turn note", "body": "**Portal note body**"})
	if _, err := f.turns[0].Relate("artifact", note.Ref()); err != nil {
		t.Fatal(err)
	}
	f.items = append(f.items, note)
	for _, tc := range []struct {
		index      int
		view, text string
	}{{3, "lane", "Readable summary"}, {1, "document", "Full local document"}, {4, "context_item", "Full local document"}, {5, "context_item", "https://example.com"}, {6, "context_item", "https://example.com/pr/1"}, {7, "note", "Portal note body"}} {
		h := mountTurns(t, f.proto)
		h.selectNavRef(f.items[tc.index].Ref())
		h.key("enter")
		child, ok := h.region("focus").InnerTabs().ActivePage()
		if !ok || child.Route().View != tc.view {
			t.Fatalf("Portal opened %+v, want %s", child.Route(), tc.view)
		}
		if text := agentPageText(t, f.proto, h.screen); !strings.Contains(text, tc.text) {
			t.Fatalf("Portal missing %q: %s", tc.text, text)
		}
	}
}

func TestRichArtifactFileAndInlineContent(t *testing.T) {
	_, p := openPrototypeStore(t)
	md := artifactFile(t, "design.md", "## File heading\n\n**File-backed content**")
	code := artifactFile(t, "sample.go", "package sample\n\n// ``` stays inside the fence\nfunc Read() {}")
	for _, tc := range []struct {
		name, kind, view, want string
		fields                 values.Map
	}{
		{"document path", "document", "document", "**File-backed content**", values.Map{"path": md}},
		{"document filePath", "document", "document", "**File-backed content**", values.Map{"filePath": md}},
		{"file URL", "document", "document", "**File-backed content**", values.Map{"path": "file://" + md}},
		{"file fallback", "document", "document", "**File-backed content**", values.Map{"path": md + ".missing", "filePath": md}},
		{"relative document", "document", "document", "**File-backed content**", values.Map{"path": filepath.Base(md), "baseDir": filepath.Dir(md)}},
		{"document code", "document", "document", "````go\npackage sample", values.Map{"path": code}},
		{"inline wins", "document", "document", "Inline document", values.Map{"path": md, "body": "Inline document"}},
		{"markdown wins", "document", "document", "Markdown document", values.Map{"path": md, "body": "Inline document", "markdown": "Markdown document"}},
		{"missing file", "document", "document", "Cannot preview", values.Map{"path": md + ".missing"}},
		{"context file", "context", "context_item", "**File-backed content**", values.Map{"contextKind": "file", "value": md}},
		{"context code file", "context", "context_item", "````go\npackage sample", values.Map{"contextKind": "file", "value": code}},
		{"context snippet", "context", "context_item", "```\nfmt.Println", values.Map{"contextKind": "code", "code": "fmt.Println(42)"}},
		{"context notes", "context", "context_item", "## Notes", values.Map{"notes": "## Notes\nUseful details"}},
		{"note body", "note", "note", "**Note body**", values.Map{"body": "**Note body**"}},
		{"note content", "note", "note", "**Note content**", values.Map{"content": "**Note content**"}},
		{"empty note", "note", "note", "No content yet.", values.Map{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fields["title"] = tc.name
			rec := mustCreate(t, p.Records(), tc.kind, tc.fields)
			screen := openRichArtifact(t, p, rec, tc.view)
			assertAgentMarkdown(t, p, screen, tc.want)
			text := agentPageText(t, p, screen)
			if strings.Contains(tc.want, "File-backed") && !strings.Contains(text, "File-backed content") {
				t.Fatalf("file content not painted: %s", text)
			}
			if strings.Contains(tc.name, "wins") {
				if strings.Contains(text, "File-backed content") {
					t.Fatal("file replaced inline content")
				}
			}
		})
	}
	// Projection is pure: once loaded, deleting the file cannot change the tree.
	rec := mustCreate(t, p.Records(), "document", values.Map{"title": "Pure projection", "path": md})
	screen := openRichArtifact(t, p, rec, "document")
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	assertAgentMarkdown(t, p, screen, "**File-backed content**")
}

func TestRichArtifactContextValuesAndLinks(t *testing.T) {
	_, p := openPrototypeStore(t)
	var linked []values.Record
	for _, kind := range []string{"task", "pane", "turn"} {
		linked = append(linked, mustCreate(t, p.Records(), kind, values.Map{"title": "Linked " + kind}))
	}
	for _, kind := range []string{"url", "pr"} {
		t.Run(kind, func(t *testing.T) {
			value := fmt.Sprintf("https://example.test/%s/123?check=full&view=rich", kind)
			rec := mustCreate(t, p.Records(), "context", values.Map{"title": "Reference", "contextKind": kind, "value": value})
			for _, item := range linked {
				if _, err := rec.Relate("about", item.Ref()); err != nil {
					t.Fatal(err)
				}
			}
			screen := openRichArtifact(t, p, rec, "context_item")
			if text := agentPageText(t, p, screen); !strings.Contains(text, value) {
				t.Fatalf("full value missing: %s", text)
			}
			links := screen.Top().Page().Regions()[2].Nav().Items().Items()
			for _, item := range linked {
				if !slices.Contains(portalRefs(links), item.Ref()) {
					t.Errorf("missing linked %s", item.Ref())
				}
			}
		})
	}
}

func TestRichArtifactContentConfigurationIsNounIndependent(t *testing.T) {
	_, p := openPrototypeStore(t)
	file := artifactFile(t, "custom.txt", "## Configured content\n\nWorks for any record")
	definition := mustLoad(t, p.Config(), values.Ref{Kind: "page", ID: "document"})
	mustSet(t, definition, "regions", []values.Map{{
		"id": "custom", "kind": "markdown", "viewKey": "stored_page",
		"source":     values.Map{"from": "record"},
		"viewParams": values.Map{"fileFields": []string{"attachment"}, "markdownExtensions": []string{".txt"}},
	}})
	rec := mustCreate(t, p.Records(), "task", values.Map{"title": "Custom task content", "attachment": file})
	page, err := p.UI().Open(rec.Route("document"))
	if err != nil {
		t.Fatal(err)
	}
	assertAgentMarkdown(t, p, p.UI().Mount(page), "## Configured content", "Works for any record")
	if !rec.Field("body").IsZero() {
		t.Fatal("preview mutated the record")
	}
}
