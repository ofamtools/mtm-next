package subsystems

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/serving"
	appui "ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

type textPrimitiveSettings struct{ disablePrefixes bool }

func (s textPrimitiveSettings) Bool(key string, fallback bool) bool {
	if key == "input.prefixAutocomplete" && s.disablePrefixes {
		return false
	}
	return fallback
}
func (textPrimitiveSettings) Int(_ string, fallback int) int          { return fallback }
func (textPrimitiveSettings) String(_ string, fallback string) string { return fallback }

func textPrimitiveFixture(t *testing.T, settings values.SettingsReader) (*Prototype, string) {
	t.Helper()
	home := t.TempDir()
	skill := filepath.Join(home, ".codex", "skills", "qx-review", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: qx-review\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := data.OpenTestDB(filepath.Join(home, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	tools := aitools.New(aitools.Options{Home: home, BinDir: filepath.Join(home, "bin")})
	return newConfiguredPrototype(store, settings, cfg, tools), skill
}

func textPrimitiveMount(t *testing.T, p *Prototype, key, template string, params values.Map) values.Screen {
	t.Helper()
	const pageID = "f8-text"
	page, err := p.UI().Preview(p.reader, values.PageConfig{
		ID: pageID, Regions: []values.RegionConfig{{ID: "editor", Kind: values.RegionDetail,
			ViewKey: key, TemplateRef: template, ViewParams: params}},
	}, values.Route{View: pageID})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func textPrimitiveKey(t *testing.T, p *Prototype, screen values.Screen, key, text string) (values.Screen, values.Frame) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 148, Height: 30}}
	next, frame, _, err := p.Step(screen, values.KeyEvent{Key: key, Text: text}, target)
	if err != nil {
		t.Fatalf("typing %q: %v", key, err)
	}
	return next, frame
}

func currentTextPrimitive(t *testing.T, s values.Screen) values.TextInput {
	t.Helper()
	r, _ := s.Top().Page().FocusedRegion()
	in, ok := r.Input()
	if !ok {
		t.Fatal("focused region has no mountable TextInput")
	}
	return in
}

func TestUITemplatePrimitivesSelector(t *testing.T) {
	p, _ := textPrimitiveFixture(t, nil)
	tag, err := p.Records().Create("tag", values.Map{"title": "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		params    values.Map
		wantLabel string
		wantValue any
	}{
		{"freeform", values.Map{"values": []any{"Plum", "Mint"}}, "Plum", "Plum"},
		{"structured", values.Map{"values": []any{
			values.Map{"id": "hidden-label", "key": "internal-plum", "label": "Plum", "category": "Fruit"},
			values.Map{"id": "hidden-label-2", "key": "internal-mint", "label": "Mint", "category": "Herb"},
		}, "display_format": "{{label}} ({{category}})", "value": "key"}, "Plum (Fruit)", "internal-plum"},
		{"query", values.Map{"query": values.Map{"kind": "tag"}, "display_format": "{{title}} ({{id}})"}, "Acme (" + tag.Ref().ID + ")", tag.Ref().ID},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.params["submitVerb"] = "record.set"
			tc.params["submitArgs"] = values.Map{"record": tag.Ref().String(), "field": "description", "value": "$step.input"}
			s := textPrimitiveMount(t, p, "", "selector.autocomplete", tc.params)
			s, frame := textPrimitiveKey(t, p, s, "paste", tc.wantLabel[:2])
			if !strings.Contains(frame.String(), tc.wantLabel) {
				t.Fatalf("filtered label %q did not render\n%s", tc.wantLabel, frame.String())
			}
			in := currentTextPrimitive(t, s)
			if items, _ := in.Completions(); len(items) != 1 || items[0].Label != tc.wantLabel {
				t.Fatalf("filter did not isolate %q: %+v", tc.wantLabel, items)
			}
			s, _ = textPrimitiveKey(t, p, s, "enter", "")
			in = currentTextPrimitive(t, s)
			if in.SelectedValue() != tc.wantValue || in.Value() != tc.wantLabel {
				t.Fatalf("accepted %q as %#v, want %q as %#v", in.Value(), in.SelectedValue(), tc.wantLabel, tc.wantValue)
			}
			rec, err := p.Records().Load(tag.Ref())
			if err != nil || rec.Field("description").Value != tc.wantValue {
				t.Fatalf("configured submit action stored %#v, want %#v (%v)", rec.Field("description").Value, tc.wantValue, err)
			}
		})
	}
}

func TestUITemplatePrimitivesInput(t *testing.T) {
	p, skillPath := textPrimitiveFixture(t, nil)
	s := textPrimitiveMount(t, p, "", "primitive.input", values.Map{"minHeight": 1, "initialHeight": 1})
	tree := p.UI().Project(s)
	found := false
	for _, node := range tree.Nodes() {
		if node.Kind == "input" && node.ID == tree.FocusID() {
			found = node.Box.FixedH == 1 && node.Box.MinH == 1 && node.Props["multiline"] == true
		}
	}
	if !found {
		t.Fatal("compact input is not the focused multiline primitive")
	}
	if _, err := p.Records().Create("tag", values.Map{"title": "f8-live-tag"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "path.txt")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ typed, display, accepted string }{
		{"@" + strings.TrimSuffix(path, ".txt"), path, "@" + path},
		{"$qx-re", skillPath, "$qx-review"},
		{"#f8-live", "f8-live-tag", "#f8-live-tag"},
		{"/screen.nextT", "screen.nextTab", "/screen.nextTab"},
	}
	for _, tc := range cases {
		var frame values.Frame
		s, frame = textPrimitiveKey(t, p, s, "paste", tc.typed)
		if !completionDisplays(p, s, tc.display) {
			t.Fatalf("%q: dropdown did not display %q\n%s", tc.typed, tc.display, frame.String())
		}
		s, _ = textPrimitiveKey(t, p, s, "tab", "")
		if got := currentTextPrimitive(t, s).Value(); !strings.HasSuffix(got, tc.accepted) {
			t.Fatalf("after accepting %q, buffer is %q, want suffix %q", tc.typed, got, tc.accepted)
		}
		s, _ = textPrimitiveKey(t, p, s, "shift+enter", "")
	}
	in := currentTextPrimitive(t, s)
	if strings.Count(in.Value(), "\n") != len(cases) || strings.Contains(in.Value(), skillPath) {
		t.Fatalf("multiline buffer includes incorrect text: %q", in.Value())
	}
	t.Run("disabled", func(t *testing.T) {
		p, _ := textPrimitiveFixture(t, textPrimitiveSettings{disablePrefixes: true})
		s := textPrimitiveMount(t, p, "primitive.input", "", nil)
		s, _ = textPrimitiveKey(t, p, s, "paste", "/screen.nextT")
		if candidates, _ := currentTextPrimitive(t, s).Completions(); len(candidates) != 0 {
			t.Fatalf("opt-out left suggestions enabled: %+v", candidates)
		}
		tree := p.UI().Project(s)
		for _, node := range tree.Nodes() {
			if node.ID == tree.FocusID() && node.Box.FixedH == 3 && node.Props["multiline"] == true {
				return
			}
		}
		t.Fatal("default input geometry is not three lines")
	})
}

func completionDisplays(p *Prototype, screen values.Screen, want string) bool {
	for _, node := range p.UI().Project(screen).Nodes() {
		if text, ok := node.Props["text"].(string); ok && strings.Contains(text, want) && strings.Contains(node.ID, "/completions/") {
			return true
		}
	}
	return false
}

func TestUITemplatePrimitivesDirList(t *testing.T) {
	files := filesystem.New(t.TempDir())
	root := files.Root()
	dir := filepath.Join(root, "Nested directory")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"report.html", "data.json", "data.csv", "guide.md", "layout.mmd"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "o-md"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	registerFilesForTest(t, files)
	var launches [][]string
	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{
		Home: root, BinDir: bin, GOOS: "darwin", ExecRunner: integrationHandler(func(argv []string) error {
			launches = append(launches, argv)
			return nil
		}),
	}))
	assertDirListComposition(t, p, dir)

	screen = filesTestCommand(t, p, screen, "route.open", values.Args{"view": "files"})
	picker := filesTestKey(t, p, filesTestKey(t, p, screen, "g"), "o")
	if picker.ActiveRoute().View != "modal.picker" {
		t.Fatalf("file actions opened %s", picker.FormatSummary())
	}
	gotActions := make(map[string]string)
	for _, choice := range picker.Top().Page().Regions()[0].Nav().Items().Items() {
		gotActions[choice.Field("name").DisplayText()] = choice.Field("command").DisplayText()
	}
	wantActions := map[string]string{
		"parent_dir": "filesystem.parentDir", "cd": "file.cd", "yank": "file.yankPath",
		"open": "file.openTarget", "reveal": "file.reveal", "open-with": "file.openWith",
	}
	for name, verb := range wantActions {
		if gotActions[name] != verb {
			t.Fatalf("action %s = %q, want %q; choices %v", name, gotActions[name], verb, gotActions)
		}
	}

	act := func(name, path string) {
		t.Helper()
		args := values.Args{"record": values.Ref{Kind: "file", ID: path}, "name": name}
		target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}
		next, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{Verb: "record.runAction", Args: args}}, target)
		if err != nil {
			t.Fatalf("file action %s: %v", name, err)
		}
		screen = next
	}
	act("cd", dir)
	if got := files.CurrentDir(); got != dir {
		t.Fatalf("cd = %q, want %q", got, dir)
	}
	path := filepath.Join(dir, "report.html")
	act("yank", path)
	yanked, err := p.storedRegister(registerUnnamed)
	if err != nil || yanked.Text() != path || !filepath.IsAbs(yanked.Text()) {
		t.Fatalf("yanked = %q, %v, want the absolute path %q", yanked.Text(), err, path)
	}
	screen = screen.ClearToasts()
	act("cd", path)
	if got := files.CurrentDir(); got != dir || len(screen.Notifications()) == 0 {
		t.Fatalf("cd accepted file target %q, directory = %q", path, got)
	}
	screen = screen.ClearToasts()
	act("open", path)
	act("reveal", path)
	wantLaunches := [][]string{{"open", path}, {"open", "-R", path}}
	if !slices.EqualFunc(launches, wantLaunches, slices.Equal[[]string]) {
		t.Fatalf("open and reveal argv = %q, want %q", launches, wantLaunches)
	}

	for file, names := range map[string][]string{
		"report.html": {"browser", "system"},
		"data.json":   {"o-json", "system"},
		"data.csv":    {"o-csv", "system"},
		"layout.mmd":  {"o-mmd", "system"},
		"guide.md":    {"tui-markdown", "system"},
	} {
		act("open-with", filepath.Join(dir, file))
		if screen.ActiveRoute().View != "artifact_handlers" {
			t.Fatalf("Open with %s opened %s", file, screen.FormatSummary())
		}
		choices := screen.Top().Page().Regions()[0].Nav().Items().Items()
		for _, name := range names {
			if !slices.ContainsFunc(choices, func(row values.Record) bool { return row.Field("handlerId").DisplayText() == name }) {
				t.Errorf("Open with %s is missing %s", file, name)
			}
		}
		if file == "guide.md" && !slices.ContainsFunc(choices, func(row values.Record) bool {
			argv := values.Args(row.Raw()).Strings("argv")
			return len(argv) > 0 && filepath.Base(argv[0]) == "o-md"
		}) {
			t.Errorf("Open with %s omitted the installed o-md viewer", file)
		}
		screen = screen.Pop()
	}

	screen = filesTestCommand(t, p, screen, "ui.pick", values.Args{
		"page": "file_picker", "onPick": "file.yankPath", "onPickArgs": values.Args{"subject": "$picked"},
	})
	picked, ok := screen.Top().Page().Regions()[0].Nav().Items().First()
	if screen.ActiveRoute().View != "file_picker" || !ok {
		t.Fatalf("file picker did not use the directory source: %s", screen.FormatSummary())
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}
	screen, _, _, err = p.Step(screen, values.KeyEvent{Key: "enter"}, target)
	yanked, _ = p.storedRegister(registerUnnamed)
	if err != nil || screen.ActiveRoute().View != "files" || yanked.Text() != picked.Field("uri").DisplayText() {
		t.Fatalf("file picker selection = %s, yank %q, error %v", screen.FormatSummary(), yanked.Text(), err)
	}

	screen = screen.ClearToasts()
	act("parent_dir", path)
	if got := files.CurrentDir(); got != root {
		t.Fatalf("parent_dir = %q, want %q", got, root)
	}
}

func TestUITemplatePrimitivesStoredDirectory(t *testing.T) {
	files := filesystem.New(t.TempDir())
	root := files.Root()
	dir := filepath.Join(root, "MCP directory child")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	registerFilesForTest(t, files)
	_, p := newUIMCPPhase2Fixture(t)
	screen := primitivePage(t, p, primitiveTestPane(t, p, root), "stored-directory", values.Map{
		"kind": "template", "props": values.Map{"templateRef": "dir.list"},
	})
	assertEntry := func(want string) {
		t.Helper()
		region, ok := screen.Top().Page().FocusedRegion()
		rec, found := region.Nav().Selected()
		if !ok || !found || rec.Kind() != "file" || rec.Title() != want {
			t.Fatalf("authored directory selected %s (%v), want file %q", rec.Ref(), found, want)
		}
		for _, node := range p.UI().Project(screen).Nodes() {
			if node.Kind == "table" && slices.Contains(values.Args(node.Props).Strings("rowRefs"), rec.Ref().String()) {
				return
			}
		}
		t.Fatalf("authored directory table omitted selected record %s", rec.Ref())
	}
	assertEntry(filepath.Base(dir))
	ref := values.Ref{Kind: data.KindPage, ID: "stored-directory"}
	if got := screen.Top().Page().Record().Ref(); got != ref {
		t.Fatalf("authored page subject = %s, want %s", got, ref)
	}
	picker := filesTestKey(t, p, filesTestKey(t, p, screen, "g"), "o")
	if picker.ActiveRoute().View != "modal.picker" {
		t.Fatalf("file actions from authored directory opened %s", picker.FormatSummary())
	}
	screen = filesTestKey(t, p, screen, "enter")
	if got := files.CurrentDir(); got != dir {
		t.Fatalf("authored directory Enter moved to %q, want %q", got, dir)
	}
	assertEntry("nested.txt")
	screen = filesTestKey(t, p, screen, "-")
	assertEntry(filepath.Base(dir))

	page, err := p.UI().Open(values.Route{View: "ui_page", Ref: &ref, SetSpec: &values.QuerySpec{
		Where: values.Map{"dir": dir},
	}})
	if err != nil {
		t.Fatal(err)
	}
	screen = p.UI().Mount(page)
	assertEntry("nested.txt")

	screen = primitivePage(t, p, primitiveTestPane(t, p, root), "stored-directory-source", values.Map{
		"kind": "template",
		"props": values.Map{
			"templateRef": "dir.list",
			"source":      values.Map{"from": "query", "kind": "file", "where": values.Map{"dir": dir}},
		},
	})
	assertEntry("nested.txt")
}

func assertDirListComposition(t *testing.T, p *Prototype, dir string) {
	t.Helper()
	cfg := values.PageConfig{ID: "dir-preview", Regions: []values.RegionConfig{{ID: "list", Kind: values.RegionList, TemplateRef: "dir.list"}}}
	route := values.Route{View: "dir-preview", SetSpec: &values.QuerySpec{Where: values.Map{"dir": dir}}}
	page, err := p.UI().Preview(p.reader, cfg, route)
	if err != nil {
		t.Fatal(err)
	}
	entries := page.Regions()[0]
	if entries.Nav().Items().Len() != 5 || !slices.Contains(entries.ActiveInteractiveViews(), "dir.list") {
		t.Fatalf("template did not use a live directory query and its view: %s, %d rows", entries.ViewKey(), entries.Nav().Items().Len())
	}
	cfg.Regions[0].Source = values.SourceConfig{From: "query", Kind: "task"}
	overridden, err := p.UI().Preview(p.reader, cfg, values.Route{View: "dir-preview"})
	if err != nil || overridden.Regions()[0].Nav().Items().Len() != 0 {
		t.Fatalf("explicit page source did not override template scope: %v", err)
	}
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "index.view"})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ preference, view string }{{"cards", "cards"}, {"table", "composition"}} {
		if _, err := setting.Patch(values.Map{"value": test.preference}); err != nil {
			t.Fatal(err)
		}
		page, err := p.UI().Open(values.Route{View: "files"})
		if err != nil {
			t.Fatal(err)
		}
		if got := page.Regions()[0].ViewKey(); got != test.view {
			t.Errorf("Files view with %s preference = %s, want %s", test.preference, got, test.view)
		}
	}
}

func TestUITemplatePrimitivesInline(t *testing.T) {
	registry := appui.NewViewRegistry(nil)
	cases := []struct {
		key, text string
		params    values.Map
	}{
		{"primitive.glyph", "◆", values.Map{"symbol": "◆"}},
		{"primitive.label", "Ready", values.Map{"text": "Ready", "bold": true, "dim": true}},
		{"primitive.badge", "✓ Done", values.Map{"label": "Done", "glyph": "✓"}},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			tc.params["tone"] = "success"
			node, err := registry.Build(tc.key, values.ViewInput{Params: tc.params})
			if err != nil || node.Kind != "text" || node.Props["text"] != tc.text || node.Tone != "success" {
				t.Fatalf("project %s = %+v, %v", tc.key, node, err)
			}
			target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 20, Height: 2}}
			frame, err := rendering.New().Paint(viewtree.New(node, "", nil, nil, values.Screen{}), target)
			if err != nil || !strings.Contains(frame.String(), tc.text) {
				t.Fatalf("paint = %q, %v", frame.String(), err)
			}
			if tc.key == "primitive.label" && (!strings.Contains(frame.String(), "\x1b[1;2;") && !strings.Contains(frame.String(), ";1;2;")) {
				t.Fatalf("label has no bold and dim style: %q", frame.String())
			}
			if tc.key == "primitive.badge" {
				runs, err := json.Marshal(node.Props["runs"])
				if err != nil || !strings.Contains(string(runs), `"kind":"badge"`) {
					t.Fatalf("badge runs = %s, %v", runs, err)
				}
			}
		})
	}
}

type primitiveTestSettings map[string]bool

func (s primitiveTestSettings) Bool(key string, fallback bool) bool {
	if value, ok := s[key]; ok {
		return value
	}
	return fallback
}
func (primitiveTestSettings) String(_ string, fallback string) string { return fallback }
func (primitiveTestSettings) Int(_ string, fallback int) int          { return fallback }

func paintPrimitiveTest(t *testing.T, tree viewtree.ViewTree, settings values.SettingsReader) values.Frame {
	t.Helper()
	frame, err := rendering.NewWithSettings(settings).Paint(tree,
		values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 35, Height: 16}})
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func primitivePage(t *testing.T, p *Prototype, pane, id string, root values.Map) values.Screen {
	t.Helper()
	meta := serving.CallContext{PaneID: pane}
	callUIMCP(t, p, meta, "ui.create_page", values.Map{"id": id, "title": id, "root": root})
	ref := values.Ref{Kind: data.KindPage, ID: id}
	page, err := p.UI().Open(values.Route{View: "ui_page", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func primitiveTestPane(t *testing.T, p *Prototype, cwd string) string {
	t.Helper()
	pane, err := p.Records().Create(data.KindPane, values.Map{"title": "Source pane", "cwd": cwd})
	if err != nil {
		t.Fatal(err)
	}
	return pane.Ref().ID
}

func TestUITemplatePrimitivesColumnOrder(t *testing.T) {
	_, p := newUIMCPPhase2Fixture(t)
	pane := primitiveTestPane(t, p, t.TempDir())
	var children []values.Map
	for _, label := range []string{"A", "B", "C", "D", "E"} {
		children = append(children, values.Map{"id": label, "kind": "text", "props": values.Map{"text": label}})
	}
	grid := values.Map{"id": "grid", "kind": "grid", "cols": 3, "gap": 1, "children": children}
	screen := primitivePage(t, p, pane, "column-major", grid)
	tree := p.UI().Project(screen)
	assertFlow := func(tree viewtree.ViewTree, settings values.SettingsReader, pairs ...[2]string) {
		t.Helper()
		rects := paintPrimitiveTest(t, tree, settings).Layout().Rects()
		for _, pair := range pairs {
			first, second := rects[pair[0]], rects[pair[1]]
			if first.X != second.X || first.Y >= second.Y {
				t.Fatalf("want %s above %s in one column; rects = %+v", pair[0], pair[1], rects)
			}
		}
	}
	assertFlow(tree, nil, [2]string{"A", "B"}, [2]string{"C", "D"})
	disabled := primitiveTestSettings{"ui.verticalColumns": false}
	assertFlow(tree, disabled, [2]string{"A", "D"}, [2]string{"B", "E"})
	grid["props"] = values.Map{"columnOrder": "vertical"}
	for _, label := range []string{"F", "G"} {
		children = append(children, values.Map{"id": label, "kind": "text", "props": values.Map{"text": label}})
	}
	grid["children"] = children
	screen = primitivePage(t, p, pane, "column-major-ragged", grid)
	assertFlow(p.UI().Project(screen), disabled, [2]string{"A", "C"}, [2]string{"D", "E"}, [2]string{"F", "G"})
}

func TestUITemplatePrimitivesMarkdown(t *testing.T) {
	registry := appui.NewViewRegistry(nil)
	cases := []struct {
		id, key, source string
		params          values.Map
	}{
		{"heading", "md.heading", "###### Notes", values.Map{"text": "Notes", "level": 6}},
		{"left", "md.paragraph", "First", values.Map{"text": "First"}},
		{"right", "md.paragraph", "Second", values.Map{"text": "Second"}},
		{"bullet", "md.bullet", "  - Alpha", values.Map{"text": "Alpha", "nestingLevel": 1}},
		{"bullet2", "md.bullet", "- Bravo", values.Map{"text": "Bravo"}},
		{"number", "md.numbered", "    7. Seven", values.Map{"text": "Seven", "index": 7, "nestingLevel": 2}},
		{"check", "md.checklistItem", "- [x] Done", values.Map{"text": "Done", "checked": true}},
		{"link", "md.link", "[Go](https://example.test)", values.Map{"text": "Go", "href": "https://example.test"}},
		{"code", "md.code", "```go\ncode\n```", values.Map{"text": "code", "language": "go"}},
		{"quote", "md.quote", "> quote\n> second", values.Map{"text": "quote\nsecond"}},
		{"divider", "md.divider", "---", values.Map{}},
	}
	var children []values.Map
	for _, tc := range cases {
		tc.params["id"] = tc.id
		node, err := registry.Build(tc.key, values.ViewInput{Params: tc.params})
		if err != nil || node.Kind != "markdown" || node.Props["markdown"] != tc.source {
			t.Fatalf("%s = %+v, %v", tc.key, node, err)
		}
		if tc.id == "link" {
			var labels []string
			for _, action := range node.Actions {
				labels = append(labels, action.Label)
			}
			if !slices.Equal(labels, []string{"Open", "Yank", "Follow"}) {
				t.Fatalf("link actions = %+v", node.Actions)
			}
		}
		tc.params["viewKey"] = tc.key
		children = append(children, values.Map{"id": tc.id, "kind": "view", "props": tc.params})
	}
	_, p := newUIMCPPhase2Fixture(t)
	screen := primitivePage(t, p, primitiveTestPane(t, p, t.TempDir()), "spacing", values.Map{
		"id": "layout", "kind": "vstack", "children": children[:6],
	})
	tree := p.UI().Project(screen)
	assertSpacing := func(settings values.SettingsReader, extra int) {
		t.Helper()
		frame := paintPrimitiveTest(t, tree, settings)
		if !strings.Contains(frame.String(), "    7. Seven") || !strings.Contains(frame.String(), "  • Alpha") {
			t.Fatalf("list did not preserve nesting/index: %q", frame.String())
		}
		rects := frame.Layout().Rects()
		_, region := screen.Top().Page().FocusedLeaf()
		prefix := values.RegionViewID(0, region.ID()) + "/authored/"
		for _, pair := range [][2]string{{"0", "1"}, {"1", "2"}, {"2", "3"}} {
			a, b := rects[prefix+pair[0]], rects[prefix+pair[1]]
			if gap := b.Y - (a.Y + a.H); gap != extra {
				t.Fatalf("gap between %s and %s = %d, want %d, rects = %v", pair[0], pair[1], gap, extra, rects)
			}
		}
		a, b := rects[prefix+"3"], rects[prefix+"4"]
		if b.Y != a.Y+a.H {
			t.Fatalf("same-type bullets are separated: %v", rects)
		}
	}
	assertSpacing(nil, 1)
	assertSpacing(primitiveTestSettings{"markdown.blockSpacing": false}, 0)
}

func TestUITemplatePrimitivesStoredPageChecklist(t *testing.T) {
	_, p := newUIMCPPhase2Fixture(t)
	base := t.TempDir()
	path := filepath.Join(base, "checklist.md")
	const before = "- [ ] First\n\n- [ ] Second\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	screen := primitivePage(t, p, primitiveTestPane(t, p, base), "primitive-checklist", values.Map{
		"kind": "vstack", "children": []values.Map{
			{"kind": "text", "id": "native", "props": values.Map{"text": "Native"}},
			{"kind": "template", "props": values.Map{"templateRef": "primitive.glyph", "symbol": "◆"}},
			{"kind": "view", "props": values.Map{"viewKey": "md.checklistItem", "path": "checklist.md", "index": 1}},
		},
	})
	checkbox := func(screen values.Screen) (string, int) {
		t.Helper()
		tree := p.UI().Project(screen)
		root := tree.Root()
		if root.Find("native") == nil {
			t.Fatal("native authored node was lost")
		}
		glyph := false
		for _, node := range tree.Nodes() {
			glyph = glyph || node.Props["text"] == "◆"
		}
		if !glyph {
			t.Fatal("authored template was not projected")
		}
		for _, node := range tree.Nodes() {
			if node.Props["markdownBlock"] == "md.checklistItem" {
				return values.Args(node.Props).String("markdown", ""), len(node.Actions)
			}
		}
		t.Fatal("authored checklist item wasn't projected")
		return "", 0
	}
	text, actions := checkbox(screen)
	if text != "- [ ] Second" || actions != 1 {
		t.Fatalf("before = %q (%d actions)", text, actions)
	}
	screen = filesTestKey(t, p, screen, "g")
	screen = filesTestKey(t, p, screen, ";")
	if screen.Top().Z() != 1 {
		t.Fatalf("node action picker did not open: %+v", screen.ActiveRoute())
	}
	screen = filesTestKey(t, p, screen, "enter")
	if got, _ := checkbox(screen); got != "- [x] Second" {
		t.Fatalf("after = %v", got)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "- [ ] First\n\n- [x] Second\n" {
		t.Fatalf("file = %q, %v", content, err)
	}
}

func TestUITemplatePrimitivesStoredPageEditor(t *testing.T) {
	for _, wrapper := range []string{"view", "template"} {
		t.Run(wrapper, func(t *testing.T) {
			_, p := newUIMCPPhase2Fixture(t)
			tag, err := p.Records().Create("tag", values.Map{"title": "Selection target"})
			if err != nil {
				t.Fatal(err)
			}
			props := values.Map{
				"values": []values.Map{
					{"id": "p", "name": "Plum"},
					{"id": "m", "name": "Mint"},
				},
				"display_format": "{{name}}",
				"submitVerb":     "record.set",
				"submitArgs": values.Map{
					"record": tag.Ref().String(), "field": "description", "value": "$step.input",
				},
			}
			if wrapper == "view" {
				props["viewKey"] = "selector.autocomplete"
			} else {
				props["templateRef"] = "selector.autocomplete"
			}
			screen := primitivePage(t, p, primitiveTestPane(t, p, t.TempDir()), "authored-selector", values.Map{
				"kind": "vstack", "children": []values.Map{
					{"kind": "text", "props": values.Map{"text": "Select a value"}},
					{"kind": wrapper, "props": props},
				},
			})
			tree := p.UI().Project(screen)
			if !strings.HasSuffix(tree.FocusID(), "/authored/1/input") {
				t.Fatalf("authored editor focus = %q", tree.FocusID())
			}
			target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}
			screen, frame, _, err := p.Step(screen, values.KeyEvent{Key: "paste", Text: "Mi"}, target)
			if err != nil || !strings.Contains(frame.String(), "Mint") {
				t.Fatalf("authored editor filtering failed: %v\n%s", err, frame.String())
			}
			screen = filesTestKey(t, p, screen, "enter")
			want, err := p.Records().Load(tag.Ref())
			if err != nil || want.Field("description").DisplayText() != "m" {
				t.Fatalf("stored selector accepted wrong value: %v (%v)", want.Field("description").Value, err)
			}
			_, region := screen.Top().Page().FocusedLeaf()
			editor, ok := region.Input()
			if !ok || editor.Value() != "Mint" {
				t.Fatalf("authored selector editor state = %+v", editor)
			}
		})
	}
}
