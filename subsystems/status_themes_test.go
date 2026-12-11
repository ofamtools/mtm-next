package subsystems_test

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/rendering"
	appui "ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

func statusPrototype(t *testing.T) *subsystems.Prototype {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "records.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return subsystems.NewConfiguredPrototype(store, nil, cfg)
}
func createRecord(t *testing.T, p *subsystems.Prototype, kind string, fields values.Map) values.Record {
	t.Helper()
	rec, err := p.Records().Create(kind, fields)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}
func statusANSI(color string) string {
	var r, g, b int
	_, _ = fmt.Sscanf(color, "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("38;2;%d;%d;%d", r, g, b)
}

// assertTextColor checks the foreground attached to the actual visible label,
// not another colored cell elsewhere in the frame.
func assertTextColor(t *testing.T, output, label, color string) {
	t.Helper()
	sgr := regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	matches := sgr.FindAllStringSubmatchIndex(output, -1)
	current := ""
	offset := 0
	found := false
	check := func(text string) {
		if strings.Contains(text, label) && current == color {
			found = true
		}
	}
	for _, m := range matches {
		check(output[offset:m[0]])
		parts := strings.Split(output[m[2]:m[3]], ";")
		for i := 0; i < len(parts); i++ {
			switch parts[i] {
			case "", "0", "39":
				current = ""
			case "38", "48":
				if i+4 < len(parts) && parts[i+1] == "2" {
					if parts[i] == "38" {
						r, _ := strconv.Atoi(parts[i+2])
						g, _ := strconv.Atoi(parts[i+3])
						b, _ := strconv.Atoi(parts[i+4])
						current = fmt.Sprintf("#%02x%02x%02x", r, g, b)
					}
					i += 4
				} else if i+2 < len(parts) && parts[i+1] == "5" {
					i += 2
				}
			}
		}
		offset = m[1]
	}
	check(output[offset:])
	if !found {
		t.Fatalf("label %q has no foreground %s in %q", label, color, output)
	}
}

func paintNode(t *testing.T, p *subsystems.Prototype, tree viewtree.ViewTree) string {
	t.Helper()
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 70}})
	if err != nil {
		t.Fatal(err)
	}
	return frame.String()
}
func buildView(t *testing.T, key string, in values.ViewInput) viewtree.ViewTree {
	t.Helper()
	registry := appui.NewViewRegistry(appui.NewDecoratorRegistry())
	node, err := registry.Build(key, in)
	if err != nil {
		t.Fatal(err)
	}
	return viewtree.New(node, "", nil, nil, values.NewScreen(values.NewPage(values.PageSpec{ID: "test"}), "", values.Size{Width: 140, Height: 70}))
}

func TestGlobalStatusColorsAndOverrides(t *testing.T) {
	p := statusPrototype(t)
	theme := p.Rendering().Resolve("default")
	for _, status := range strings.Fields("running needs_you idle waiting active in_progress planned review blocked done merged dead exited failed cancelled archived paused parked") {
		tone := rendering.ResolveStatusTone(theme, p.Config().Settings(), status)
		if tone.Fg == "" {
			t.Errorf("%s has no canonical status color", status)
		}
	}
	setSetting(t, p, "status.colors", values.Map{"running": "#123456", "custom_state": "#abcdef", "review": "warning"})
	if err := p.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	for status, want := range map[string]string{"running": "#123456", "custom-state": "#abcdef", "review": theme.Color("warning"), "unregistered": theme.Tone("status").Fg} {
		if got := rendering.ResolveStatusTone(theme, p.Config().Settings(), status).Fg; got != want {
			t.Errorf("%s=%s want %s", status, got, want)
		}
	}
	for _, status := range []string{"custom-state", "unregistered"} {
		rec := createRecord(t, p, "lane", values.Map{"title": status, "laneStatus": status})
		set := values.NewRecordSet([]values.Record{rec}, nil)
		ansi := paintNode(t, p, buildView(t, "table", values.ViewInput{Set: &set, Params: values.Map{"columns": []string{"laneStatus"}}}))
		assertTextColor(t, ansi, status, rendering.ResolveStatusTone(theme, p.Config().Settings(), status).Fg)
	}
	setSetting(t, p, "status.colors.enabled", false)
	if got := rendering.ResolveStatusTone(theme, p.Config().Settings(), "running").Fg; got != theme.Color("text") {
		t.Fatalf("disabled colors=%s", got)
	}
}

func TestStatusColorsReachEveryRecordSurface(t *testing.T) {
	p := statusPrototype(t)
	setSetting(t, p, "status.colors", values.Map{"running": "#123456", "archived": "#654321", "starred": "#ff8800"})
	rec := createRecord(t, p, "lane", values.Map{"title": "Status Lane", "laneStatus": "running", "archiveStatus": "archived", "starStatus": "starred"})
	set := values.NewRecordSet([]values.Record{rec}, nil)
	for _, view := range []string{"table", "tree", "cards", "show"} {
		t.Run(view, func(t *testing.T) {
			in := values.ViewInput{Set: &set, Record: &rec, Decorators: []string{"lane_strip", "flag_gutter"}, Params: values.Map{"columns": []string{"title", "laneStatus"}, "expandAll": true}}
			ansi := paintNode(t, p, buildView(t, view, in))
			assertTextColor(t, ansi, "running", "#123456")
			if view == "tree" {
				assertTextColor(t, ansi, rendering.StatusGlyph(p.Config().Settings(), "archived"), "#654321")
				assertTextColor(t, ansi, "★", "#ff8800")
			}
			if !strings.Contains(ansi, statusANSI("#123456")) {
				t.Fatalf("%s lacks overridden running color: %q", view, ansi)
			}
		})
	}
	pane := createRecord(t, p, "pane", values.Map{"title": "Live Pane Status", "runStatus": "running"})
	page, err := p.UI().Open(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	frame, err := p.Rendering().Paint(p.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 45}})
	if err != nil {
		t.Fatal(err)
	}
	assertTextColor(t, frame.String(), "running", "#123456")
	if strings.Contains(rendering.StripEscapes(frame.String()), "unstarred") {
		t.Fatal("Live Panes added undeclared summary properties")
	}
	if !strings.Contains(rendering.StripEscapes(frame.String()), pane.Title()) || !strings.Contains(frame.String(), statusANSI("#123456")) {
		t.Fatalf("live panes lack status color: %q", frame.String())
	}
}

func TestRecordThemesOnRowsCardsAndPages(t *testing.T) {
	p := statusPrototype(t)
	for _, name := range []string{"theme-a", "theme-b"} {
		color := "#123456"
		if name == "theme-b" {
			color = "#abcdef"
		}
		_, err := p.Config().Create("theme", values.Map{"name": name, "mode": "dark", "roles": values.Map{"text": color, "accent": color, "surface": "#101010", "border": color}, "palette": values.Map{"primary": "accent", "text": "text"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	a := createRecord(t, p, "task", values.Map{"title": "Alpha themed", "theme": "theme-a", "workStatus": "active"})
	b := createRecord(t, p, "task", values.Map{"title": "Beta themed", "theme": values.Ref{Kind: "theme", ID: "theme-b"}, "workStatus": "active"})
	rows := values.NewRecordSet([]values.Record{a, b}, nil)
	for _, enabled := range []bool{true, false} {
		setSetting(t, p, "theme.recordOverrides", enabled)
		for _, view := range []string{"table", "tree", "cards"} {
			t.Run(fmt.Sprintf("%s/%t", view, enabled), func(t *testing.T) {
				node := buildView(t, view, values.ViewInput{Set: &rows, Params: values.Map{"columns": []string{"title", "workStatus"}, "expandAll": true, "cardColorBy": "theme"}})
				ansi := paintNode(t, p, node)
				if enabled {
					assertTextColor(t, ansi, "Alpha themed", "#123456")
					assertTextColor(t, ansi, "Beta themed", "#abcdef")
				}
				for _, color := range []string{"#123456", "#abcdef"} {
					if got := strings.Contains(ansi, statusANSI(color)); got != enabled {
						t.Fatalf("%s enabled=%t color %s presence=%t: %q", view, enabled, color, got, ansi)
					}
				}
			})
		}
		for _, view := range []string{"show", "edit"} {
			page, err := p.UI().Open(values.Route{View: view, Ref: refPtr(a.Ref())})
			if err != nil {
				t.Fatal(err)
			}
			frame, err := p.Rendering().Paint(p.UI().Project(p.UI().Mount(page)), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 130, Height: 55}})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(frame.String(), statusANSI("#123456")); got != enabled {
				t.Fatalf("%s record page enabled=%t has themed text=%t", view, enabled, got)
			}
		}
	}
}
func refPtr(ref values.Ref) *values.Ref { return &ref }

func TestRecordSetThemePickerPersistsAndClears(t *testing.T) {
	p := statusPrototype(t)
	rec := createRecord(t, p, "document", values.Map{"title": "Theme target", "body": "# Content"})
	field := rec.Field("theme")
	if field.Kind != values.FieldRef || field.RefKind != "theme" {
		t.Fatalf("theme is not ordinary ref property: %+v", field)
	}
	page, err := p.UI().Open(values.Route{View: "show", Ref: refPtr(rec.Ref())})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 60}}
	step := func(event values.InputEvent) {
		t.Helper()
		var err error
		screen, _, _, err = p.Step(screen, event, target)
		if err != nil {
			t.Fatal(err)
		}
	}
	step(values.CommandEvent{Command: values.Command{Verb: "record.setTheme"}})
	if screen.Top().Page().Route().View != "theme_picker" {
		t.Fatalf("wrong picker %s", screen.Top().Page().ID())
	}
	region, _ := screen.Top().Page().FocusedRegion()
	items := region.Nav().VisibleItems().Items()
	if len(items) < 2 || items[0].Field("name").DisplayText() != "" {
		t.Fatalf("missing inherit option: %+v", items)
	}
	step(values.KeyEvent{Key: "j"})
	picked, _ := screen.Top().Page().FocusedRegion()
	selected, _ := picked.Selected()
	want := selected.Field("name").DisplayText()
	step(values.KeyEvent{Key: "enter"})
	saved, err := p.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Field("theme").DisplayText(); got != want || got == "" {
		t.Fatalf("picker saved %q want %q; notifications=%v", got, want, screen.Notifications())
	}
	if p.Config().Settings().String("theme", "") != "default" {
		t.Fatal("record picker changed global theme")
	}
	step(values.CommandEvent{Command: values.Command{Verb: "record.setTheme", Args: values.Args{"subject": saved}}})
	step(values.KeyEvent{Key: "g"})
	step(values.KeyEvent{Key: "g"})
	step(values.KeyEvent{Key: "ctrl+g"})
	if p.Config().Settings().String("theme", "") != "default" {
		t.Fatal("inherit choice changed global theme")
	}
	step(values.KeyEvent{Key: "enter"})
	saved, err = p.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Field("theme").IsZero() {
		t.Fatalf("clear left theme=%v", saved.Field("theme").Value)
	}
	// Cancellation leaves the same ordinary property unchanged.
	step(values.CommandEvent{Command: values.Command{Verb: "record.setTheme", Args: values.Args{"subject": saved}}})
	step(values.KeyEvent{Key: "j"})
	step(values.KeyEvent{Key: "esc"})
	saved, err = p.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Field("theme").IsZero() {
		t.Fatal("cancel changed the record theme")
	}
	// A config-backed record uses the same ordinary editable property schema.
	theme, err := p.Config().Load(values.Ref{Kind: "theme", ID: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(theme.Fields(), func(f values.Field) bool { return f.Name == "theme" && f.Kind == values.FieldRef }) {
		t.Fatal("config record lacks universal theme ref")
	}
	if _, err = theme.Set("theme", "paper-ink"); err != nil {
		t.Fatal(err)
	}
	loaded, err := p.Config().Load(theme.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Field("theme").DisplayText() != "paper-ink" {
		t.Fatal("config record theme was not persisted")
	}
}

func TestRecordThemesOnComposedRecordPagesAndLivePanes(t *testing.T) {
	p := statusPrototype(t)
	_, err := p.Config().Create("theme", values.Map{"name": "content-theme", "roles": values.Map{"text": "#123456", "accent": "#123456", "surface": "#151515"}, "palette": values.Map{"text": "text", "primary": "accent"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		kind, view string
		fields     values.Map
	}{
		{"document", "document", values.Map{"title": "Authored document", "body": "Plain content text"}},
		{"lane", "lane", values.Map{"title": "Assigned lane", "summary": "Lane summary", "laneStatus": "running"}},
		{"pane", "pane-home", values.Map{"title": "Assigned pane", "runStatus": "running"}},
	} {
		t.Run(test.view, func(t *testing.T) {
			test.fields["theme"] = "content-theme"
			rec := createRecord(t, p, test.kind, test.fields)
			page, err := p.UI().Open(values.Route{View: test.view, Ref: refPtr(rec.Ref())})
			if err != nil {
				t.Fatal(err)
			}
			frame, err := p.Rendering().Paint(p.UI().Project(p.UI().Mount(page)), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 50}})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(frame.String(), statusANSI("#123456")) {
				t.Fatalf("%s page lacks assigned theme", test.view)
			}
		})
	}
	page, err := p.UI().Open(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	frame, err := p.Rendering().Paint(p.UI().Project(p.UI().Mount(page)), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 55}})
	if err != nil {
		t.Fatal(err)
	}
	assertTextColor(t, frame.String(), "Assigned pane", p.Rendering().Resolve("").Color("focus"))
	// Leaving the navigation parks its selection and restores the assigned
	// record text palette while retaining the selected background.
	parked := page.FocusNextRegion()
	if parked.FocusID() == page.FocusID() {
		t.Fatal("focus did not leave Live Panes navigation")
	}
	frame, err = p.Rendering().Paint(p.UI().Project(p.UI().Mount(parked)), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 55}})
	if err != nil {
		t.Fatal(err)
	}
	assertTextColor(t, frame.String(), "Assigned pane", "#123456")
}
