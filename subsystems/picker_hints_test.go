package subsystems_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func hintRows(screen values.Screen) []values.Record {
	page := screen.Top().Page()
	region, _ := page.FocusedRegion()
	return region.WithPickerHints(page.Settings()).Nav().VisibleItems().Items()
}

func pickerHintsSetting(t *testing.T, p *subsystems.Prototype, value bool) {
	t.Helper()
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "picker.hintKeys"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = setting.Set("value", value); err != nil {
		t.Fatal(err)
	}
}

func TestPickerHintSelectionAndFiltering(t *testing.T) {
	for _, view := range []string{"modal.picker", "page_picker", "theme_picker", "work_scope_picker", "crossref_picker", "ref_picker"} {
		t.Run(view, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			pickerHintsSetting(t, p, true)
			for i := 0; i < 4; i++ {
				if _, err := p.Records().Create("task", values.Map{"title": fmt.Sprintf("Option %d", i)}); err != nil {
					t.Fatal(err)
				}
			}
			params := values.Map{"items": vimRows("Alpha", "Beta", "Gamma")}
			if view == "crossref_picker" {
				params = values.Map{"kinds": []string{"task"}}
			}
			page, err := p.UI().Open(values.Route{View: view, SetSpec: &values.QuerySpec{Kind: "task"}, Params: params})
			if err != nil {
				t.Fatal(err)
			}
			selected := values.Ref{}
			page = page.UpdateRegion(page.FocusID(), func(r values.Region) values.Region {
				return r.WithSelection(func(rs values.RunState, row values.Record) values.RunState {
					selected = row.Ref()
					return rs.WithScreen(rs.Screen().Pop())
				})
			})
			origin := p.UI().Mount(page)
			rows := hintRows(origin)
			rendered, err := json.Marshal(p.UI().Project(origin).Nodes())
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(rendered), `:"key"`) {
				t.Fatal("render has no themed hint labels")
			}

			if len(rows) < 2 {
				t.Fatalf("need options, got %d", len(rows))
			}
			for _, row := range rows {
				if row.Field("badge").DisplayText() == "" {
					t.Fatalf("missing badge on %s", row.Title())
				}
			}
			moved := vimStep(t, p, origin, "j")
			r, _ := moved.Top().Page().FocusedRegion()
			if r.Nav().Window().Cursor != 1 {
				t.Fatalf("j cursor %d", r.Nav().Window().Cursor)
			}
			moved = vimStep(t, p, moved, "k")
			r, _ = moved.Top().Page().FocusedRegion()
			if r.Nav().Window().Cursor != 0 {
				t.Fatal("k did not move up")
			}
			filtering := vimStep(t, p, origin, "/", "a")
			r, _ = filtering.Top().Page().FocusedRegion()
			input, ok := r.Input()
			if !ok || input.LocalMode() != "insert" || input.Value() != "a" {
				t.Fatalf("filter input: %v %q", ok, input.Value())
			}
			for _, binding := range p.Actions().Evaluate(values.KeyEvent{Key: "1"}, filtering).Chain().Bindings() {
				if binding.Rule.Verb == "picker.chooseHint" {
					t.Fatal("hint active during insert")
				}
			}
			// Actual selection uses the same Enter resolution; specific item modes may
			// own Enter, so compare its command identity with the hinted selection.
			target := rows[1].Ref()
			before := origin.UpdateFocusedRegion(func(r values.Region) values.Region { return r.FocusChoice(target) })
			enter, ok := p.Actions().Evaluate(values.KeyEvent{Key: "enter"}, before).Command()
			if !ok {
				t.Fatal("no Enter selection")
			}
			if view == "modal.picker" || view == "crossref_picker" || view == "ref_picker" {
				if enter.Verb != "list.accept" {
					t.Fatalf("callback displaced by %s", enter.Verb)
				}
			}
			if enter.Verb == "list.accept" {
				vimStep(t, p, origin, values.Args(rows[1].Raw()).Strings("badgeKeys")...)
				if selected != target {
					t.Fatalf("selected %v, want %v", selected, target)
				}
			}
			pickerHintsSetting(t, p, false)
			for _, row := range hintRows(origin) {
				if row.Field("badgeKeys").Value != nil {
					t.Fatal("disabled hint remains")
				}
			}
			setSetting(t, p, "list.typeBuffer.mode", "instant-filter")
			disabled := vimStep(t, p, origin, "a")
			r, _ = disabled.Top().Page().FocusedRegion()
			input, ok = r.Input()
			if !ok || input.Value() != "a" {
				t.Fatalf("direct filter: %v %q", ok, input.Value())
			}
		})
	}
}

func TestPickerHintPrefixFreeAndCustomRegion(t *testing.T) {
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	var titles []string
	for i := 0; i < 90; i++ {
		titles = append(titles, fmt.Sprintf("Choice %02d", i))
	}
	loaded, err := p.UI().Open(values.Route{View: "modal.picker", Params: values.Map{"items": vimRows(titles...)}})
	if err != nil {
		t.Fatal(err)
	}
	region, _ := loaded.FocusedRegion()
	picked := values.Ref{}
	region = values.NewRegion(values.RegionSpec{ID: "custom", Kind: values.RegionList, Mode: "custom-selection", BaseMode: "picker", BaseModes: []string{"browse"}, ViewKey: "table", Nav: region.Nav()}).WithSelection(func(rs values.RunState, row values.Record) values.RunState { picked = row.Ref(); return rs })
	page := values.NewPage(values.PageSpec{ID: "custom", Regions: []values.Region{region}})
	screen := p.UI().Mount(page)
	rows := hintRows(screen)
	var codes []string
	var long values.Record
	for _, row := range rows {
		code := row.Field("badge").DisplayText()
		if len(code) > 2 {
			t.Fatalf("overlong code %q for 90 rows", code)
		}
		if code == "" || strings.ContainsAny(code, "jkh l/?qgG") {
			t.Fatalf("invalid hint %q", code)
		}
		for _, prior := range codes {
			if strings.HasPrefix(code, prior) || strings.HasPrefix(prior, code) {
				t.Fatalf("prefix collision %q %q", prior, code)
			}
		}
		codes = append(codes, code)
		if len(values.Args(row.Raw()).Strings("badgeKeys")) == 2 {
			long = row
		}
	}
	if long.Ref().IsZero() {
		t.Fatal("no two-key hints")
	}
	keys := values.Args(long.Raw()).Strings("badgeKeys")
	pending := vimStep(t, p, screen, keys[0])
	if !picked.IsZero() {
		t.Fatal("prefix accepted early")
	}
	vimStep(t, p, pending, keys[1])
	if picked != long.Ref() {
		t.Fatalf("picked %v want %v", picked, long.Ref())
	}
	pickerHintsSetting(t, p, false)
	setSetting(t, p, "list.typeBuffer.mode", "instant-filter")
	disabled := vimStep(t, p, screen, "a")
	disabledRegion, _ := disabled.Top().Page().FocusedRegion()
	input, ok := disabledRegion.Input()
	if !ok || input.Value() != "a" {
		t.Fatal("custom mounted region ignored opt-out settings")
	}
	pickerHintsSetting(t, p, true)
	// Source records retain their original data; the projection is repeatable.
	if !slices.Equal(codes, func() []string {
		var result []string
		for _, row := range hintRows(screen) {
			result = append(result, row.Field("badge").DisplayText())
		}
		return result
	}()) {
		t.Fatal("unstable hints")
	}
}

func TestPickerHintAcceptsPageThemeAndWorkScope(t *testing.T) {
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	origin := mountPickerOrigin(t, p)
	pages := listKeys(t, p, origin, "g", "p")
	var pageChoice values.Record
	for _, row := range hintRows(pages) {
		if row.Ref().ID == "theme_picker" {
			pageChoice = row
			break
		}
	}
	if pageChoice.Ref().IsZero() {
		t.Fatal("theme picker not offered")
	}
	themes := listKeys(t, p, pages, values.Args(pageChoice.Raw()).Strings("badgeKeys")...)
	assertRouteLayer(t, themes, "theme_picker", 0)
	var theme values.Record
	for _, row := range hintRows(themes) {
		if row.Ref().ID == "paper-ink" {
			theme = row
			break
		}
	}
	if theme.Ref().IsZero() {
		t.Fatal("paper-ink not offered")
	}
	listKeys(t, p, themes, values.Args(theme.Raw()).Strings("badgeKeys")...)
	if got := p.Config().Settings().String("theme", ""); got != "paper-ink" {
		t.Fatalf("hint applied theme %q", got)
	}
	f := seedWork(t, p)
	work := openWork(t, p, nil)
	scopes := listKeys(t, p, work, "P")
	var scope values.Record
	for _, row := range hintRows(scopes) {
		if row.Ref() == f.south.Ref() {
			scope = row
			break
		}
	}
	if scope.Ref().IsZero() {
		t.Fatal("South not offered")
	}
	chosen := listKeys(t, p, scopes, values.Args(scope.Raw()).Strings("badgeKeys")...)
	assertWorkScope(t, chosen, f.south.Ref(), len(work.Tabs().Pages()))
}

func TestPickerHintsPreserveExplicitBadges(t *testing.T) {
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	page, err := p.UI().Open(values.Route{View: "modal.picker", Params: values.Map{"items": []values.Map{
		{"title": "Explicit", "badge": "special", "badgeKeys": []string{"a", "a"}},
		{"title": "Label only", "badge": "f"},
		{"title": "Generated"},
		{"title": "Keys only", "badgeKeys": []string{"b", "b"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	picked := values.Ref{}
	page = page.UpdateRegion(page.FocusID(), func(r values.Region) values.Region {
		return r.WithSelection(func(rs values.RunState, row values.Record) values.RunState { picked = row.Ref(); return rs })
	})
	screen := p.UI().Mount(page)
	rows := hintRows(screen)
	if rows[0].Field("badge").DisplayText() != "special" || !slices.Equal(values.Args(rows[0].Raw()).Strings("badgeKeys"), []string{"a", "a"}) {
		t.Fatal("explicit badge changed")
	}
	if rows[1].Field("badge").DisplayText() != "f" || len(values.Args(rows[1].Raw()).Strings("badgeKeys")) == 0 {
		t.Fatal("explicit label changed")
	}
	if rows[2].Field("badge").DisplayText() == "" {
		t.Fatal("missing generated label")
	}
	for _, index := range []int{0, 1, 2, 3} {
		vimStep(t, p, screen, values.Args(rows[index].Raw()).Strings("badgeKeys")...)
		if picked != rows[index].Ref() {
			t.Fatalf("badge row %d not selected", index)
		}
	}
	table := tableNode(t, p, screen, collectionRegion(t, screen).ID())
	rendered := collectionTableRows(t, table)
	if strings.TrimSpace(rendered[0].Cells[0]) != "[aa]" || rendered[0].Cells[len(rendered[0].Cells)-1] != "special" {
		t.Fatalf("explicit label and key not retained separately: %v", rendered[0].Cells)
	}
	if strings.TrimSpace(rendered[3].Cells[0]) != "[bb]" {
		t.Fatal("key-only row lacks hint label")
	}
	original, _ := page.FocusedRegion()
	if original.Nav().VisibleItems().Items()[2].Field("badgeKeys").Value != nil {
		t.Fatal("projection mutated source")
	}
}

type pickerHintOverride struct{ values.SettingsReader }

func (s pickerHintOverride) Bool(key string, fallback bool) bool {
	if key == "picker.hintKeys" {
		return false
	}
	return s.SettingsReader.Bool(key, fallback)
}

func TestPickerHintDirectModesAndPageSettings(t *testing.T) {
	_, p := openPrototypeStore(t)
	setSetting(t, p, "list.typeBuffer.mode", "instant-filter")
	pickerHintsSetting(t, p, true)
	for _, mode := range []string{"picker", "open-page", "theme-picker"} {
		t.Run(mode, func(t *testing.T) {
			picked := values.Ref{}
			region := values.NewRegion(values.RegionSpec{ID: "options", Kind: values.RegionList, Mode: mode, BaseMode: "browse", ViewKey: "picker", Nav: values.NewNav("Options", vimRows("Alpha", "Beta"))}).WithSelection(func(rs values.RunState, row values.Record) values.RunState { picked = row.Ref(); return rs })
			screen := p.UI().Mount(values.NewPage(values.PageSpec{ID: "custom", Regions: []values.Region{region}}))
			rows := hintRows(screen)
			vimStep(t, p, screen, values.Args(rows[1].Raw()).Strings("badgeKeys")...)
			if picked != rows[1].Ref() {
				t.Fatalf("picked %v want %v", picked, rows[1].Ref())
			}
			explicit := screen.Top().Page().WithSettings(pickerHintOverride{screen.Top().Page().Settings()})
			disabled := p.UI().Mount(explicit)
			rendered, err := json.Marshal(p.UI().Project(disabled).Nodes())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rendered), `:"key"`) {
				t.Fatal("renderer ignored explicit page setting")
			}
			filtered := vimStep(t, p, disabled, "a")
			r, _ := filtered.Top().Page().FocusedRegion()
			input, ok := r.Input()
			if !ok || input.Value() != "a" {
				t.Fatal("dispatch ignored explicit page setting")
			}
		})
	}
}

func TestPickerHintWorkScopeFocusRow(t *testing.T) {
	h := mountModalHarness(t, nil, values.Size{Width: 100, Height: 30})
	pickerHintsSetting(t, h.proto, true)
	seedWork(t, h.proto)
	h.step(values.CommandEvent{Command: values.Command{Verb: "work.pickScope"}})
	bounds, rect := h.overlay(), h.listRect()
	line, text := h.cursorRow(rect)
	h.keys("j")
	nextLine, nextText := h.cursorRow(h.listRect())
	if line == nextLine && text == nextText {
		t.Fatal("work scope cursor did not move")
	}
	if h.overlay() != bounds || h.listRect() != rect {
		t.Fatal("work scope cursor movement changed geometry")
	}
}
