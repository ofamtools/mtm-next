package subsystems_test

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func vimRows(titles ...string) values.RecordSet {
	rows := make([]values.Record, 0, len(titles))
	for i, title := range titles {
		rows = append(rows, values.NewRecord(values.Ref{Kind: "task", ID: fmt.Sprint(i)}, values.Schema{Kind: "task"}, values.Map{"title": title}, nil, nil))
	}
	return values.NewRecordSet(rows, nil)
}

func vimScreen(nav values.Nav) values.Screen {
	view := "table"
	if _, outline := nav.Outline(); outline {
		view = "tree"
	} else if len(nav.Groups()) > 0 {
		view = "grouped"
	}
	return values.NewScreen(values.NewPage(values.PageSpec{ID: "vim", Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "rows", Kind: values.RegionList, ViewKey: view, Nav: nav})}}), "", values.Size{Width: 80, Height: 24})
}

func vimStep(t *testing.T, p *subsystems.Prototype, s values.Screen, keys ...string) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 80, Height: 24}}
	for _, key := range keys {
		event := values.KeyEvent{Key: key}
		if utf8.RuneCountInString(key) == 1 {
			event.Text = key
		}
		next, frame, _, err := p.Step(s, event, target)
		if err != nil {
			t.Fatalf("key %q: %v", key, err)
		}
		if strings.Contains(frame.String(), "ui: ") {
			t.Fatalf("key %q produced a view error:\n%s", key, frame.String())
		}
		s = next
	}
	return s
}

func vimWindow(t *testing.T, s values.Screen) values.Window {
	t.Helper()
	region, ok := s.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("no focused region")
	}
	return region.Nav().Window()
}

func TestPrototypeVimViewportMotions(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	titles := make([]string, 80)
	for i := range titles {
		titles[i] = fmt.Sprintf("row %02d", i)
	}
	base := vimStep(t, p, vimScreen(values.NewNav("rows", vimRows(titles...))), "f12")
	height := vimWindow(t, base).Height
	for _, tc := range []struct {
		down, up string
		stride   int
	}{{"ctrl+d", "ctrl+u", max(1, height/2)}, {"ctrl+f", "ctrl+b", height}} {
		moved := vimStep(t, p, base, tc.down)
		if got := vimWindow(t, moved).Cursor; got != tc.stride {
			t.Fatalf("%s cursor=%d want %d", tc.down, got, tc.stride)
		}
		restored := vimStep(t, p, moved, tc.up)
		if got := vimWindow(t, restored).Cursor; got != 0 {
			t.Fatalf("%s cursor=%d", tc.up, got)
		}
	}
	s := vimStep(t, p, base, "ctrl+d")
	before := vimWindow(t, s)
	s = vimStep(t, p, s, "ctrl+e")
	after := vimWindow(t, s)
	if after.Offset != before.Offset+1 || after.Cursor != before.Cursor {
		t.Fatalf("scroll down: %v -> %v", before, after)
	}
	s = vimStep(t, p, s, "ctrl+y")
	if got := vimWindow(t, s); got.Offset != before.Offset || got.Cursor != before.Cursor {
		t.Fatalf("scroll up: %v", got)
	}
	for _, tc := range []struct {
		keys   []string
		anchor string
	}{{[]string{"z", "t"}, "top"}, {[]string{"z", "z"}, "center"}, {[]string{"z", "b"}, "bottom"}} {
		start := vimStep(t, p, base, "ctrl+f", "ctrl+d")
		got := vimWindow(t, vimStep(t, p, start, tc.keys...))
		expected := got.Cursor
		if tc.anchor == "center" {
			expected -= got.Height / 2
		}
		if tc.anchor == "bottom" {
			expected -= got.Height - 1
		}
		if got.Offset != expected {
			t.Fatalf("%s offset=%d want %d", tc.anchor, got.Offset, expected)
		}
	}
	s = vimStep(t, p, base, "ctrl+f", "z", "t")
	win := vimWindow(t, s)
	for _, tc := range []struct {
		keys []string
		want int
	}{{[]string{"g", "H"}, win.Offset + win.ScrollOff}, {[]string{"M"}, win.Offset + (win.Height-1)/2}, {[]string{"g", "L"}, win.Offset + win.Height - 1 - win.ScrollOff}} {
		if got := vimWindow(t, vimStep(t, p, s, tc.keys...)).Cursor; got != tc.want {
			t.Fatalf("%v cursor=%d want %d", tc.keys, got, tc.want)
		}
	}
}

func TestPrototypeVimFindAndLineMotions(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	base := vimScreen(values.NewNav("rows", vimRows("alpha", "bravo", "cider", "delta", "cobalt", "echo", "cypress")))
	for _, tc := range []struct {
		keys []string
		want int
	}{{[]string{"t", "c"}, 1}, {[]string{"G", "g", "u", "c"}, 5}, {[]string{"G", "g", "u", "c", ","}, 5}, {[]string{"$"}, 6}, {[]string{"G", "^"}, 0}, {[]string{"G", "0"}, 0}} {
		if got := vimWindow(t, vimStep(t, p, base, tc.keys...)).Cursor; got != tc.want {
			t.Fatalf("%v cursor=%d want %d", tc.keys, got, tc.want)
		}
	}
	pending := vimStep(t, p, base, "t")
	if pending.Chord().Idle() {
		t.Fatal("find must await a character")
	}
	cancelled := vimStep(t, p, pending, "esc")
	if !cancelled.Chord().Idle() || vimWindow(t, cancelled).Cursor != 0 {
		t.Fatal("escape changed the collection")
	}
}

func TestPrototypeReadlineRealBindings(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	input := values.NewTextInput("line", "Line", "one two", "insert", nil, nil).WithHistory([]string{"first", "second"})
	base := vimScreen(values.NewNav("rows", vimRows("alpha"))).UpdateFocusedRegion(func(r values.Region) values.Region { return r.WithInput(input) })
	history := base
	for _, step := range []struct{ key, want string }{
		{"ctrl+p", "second"}, {"up", "first"}, {"ctrl+n", "second"}, {"down", "one two"},
	} {
		history = vimStep(t, p, history, step.key)
		text, ok := collectionRegion(t, history).Input()
		if !ok || text.Mode() != "insert" || text.Value() != step.want {
			t.Fatalf("%s restored %q, want %q in insert mode", step.key, text.Value(), step.want)
		}
	}
	s := vimStep(t, p, base, "ctrl+a", "X")
	region, _ := s.Top().Page().FocusedRegion()
	text, _ := region.Input()
	if text.Value() != "Xone two" || text.Cursor() != 1 {
		t.Fatalf("ctrl+a failed Readline insertion: %q cursor %d", text.Value(), text.Cursor())
	}
	s = vimStep(t, p, s, "ctrl+e", "ctrl+w", "ctrl+y", "ctrl+a", "ctrl+d")
	region, _ = s.Top().Page().FocusedRegion()
	text, _ = region.Input()
	if text.Value() != "one two" || text.Cursor() != 0 {
		t.Fatalf("kill/yank/delete = %q cursor %d", text.Value(), text.Cursor())
	}
	s = vimStep(t, p, s, "ctrl+g", "f", "t")
	region, _ = s.Top().Page().FocusedRegion()
	text, _ = region.Input()
	if text.Mode() != "normal" || text.Cursor() != 4 {
		t.Fatalf("normal find = mode %s cursor %d", text.Mode(), text.Cursor())
	}
	s = vimStep(t, p, s, "0", "i", "Z")
	region, _ = s.Top().Page().FocusedRegion()
	text, _ = region.Input()
	if text.Value() != "Zone two" {
		t.Fatalf("return to insert = %q", text.Value())
	}
	line := values.NewTextInput("find", "Find", "axbxcx", "normal", nil, nil).LineStart()
	base = base.UpdateFocusedRegion(func(r values.Region) values.Region { return r.WithInput(line) })
	s = vimStep(t, p, base, "f", "x", ";")
	region, _ = s.Top().Page().FocusedRegion()
	text, _ = region.Input()
	if text.Cursor() != 3 || s.Top().Z() != 0 {
		t.Fatalf("semicolon did not repeat text find: cursor %d, z %d", text.Cursor(), s.Top().Z())
	}
	s = vimStep(t, p, vimScreen(values.NewNav("rows", vimRows("alpha", "beta"))), "g", "/", "a", "esc")
	region, _ = s.Top().Page().FocusedRegion()
	if input, ok := region.Input(); !ok || input.Mode() != "normal" || input.Value() != "a" {
		t.Fatal("insert escape did not preserve the search in normal mode")
	}
	s = vimStep(t, p, s, "esc")
	region, _ = s.Top().Page().FocusedRegion()
	if _, ok := region.Input(); ok {
		t.Fatal("normal escape did not cancel the search")
	}
}

func TestPrototypePolymorphicGroupAndOutlineMotions(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	groups := values.NewGroupedNav("groups", values.NewGroup("first", vimRows("alpha", "bravo")), values.NewGroup("second", vimRows("cider", "delta", "echo")))
	for _, tc := range []struct {
		keys []string
		want int
	}{{[]string{"}"}, 2}, {[]string{"}", "{"}, 0}, {[]string{"}", "$"}, 4}, {[]string{"G", "^"}, 2}, {[]string{"G", "0"}, 2}} {
		if got := vimWindow(t, vimStep(t, p, vimScreen(groups), tc.keys...)).Cursor; got != tc.want {
			t.Fatalf("group %v cursor=%d want %d", tc.keys, got, tc.want)
		}
	}
	rows := []values.Record{}
	for i, row := range []struct{ id, parent string }{{"root", ""}, {"first", "root"}, {"second", "root"}, {"other", ""}} {
		fields := values.Map{"title": row.id, "rank": i}
		if row.parent != "" {
			fields["above"] = values.Ref{Kind: "task", ID: row.parent}
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "task", ID: row.id}, values.Schema{}, fields, nil, nil))
	}
	nav := values.NewNav("outline", values.NewRecordSet(rows, nil)).WithOutline(values.OutlineConfig{Parent: "above", Order: "rank"})
	for _, tc := range []struct {
		keys []string
		want int
	}{{[]string{"l"}, 1}, {[]string{"l", "}"}, 2}, {[]string{"l", "}", "{"}, 1}, {[]string{"l", "$"}, 2}, {[]string{"l", "$", "^"}, 1}, {[]string{"l", "h"}, 0}} {
		if got := vimWindow(t, vimStep(t, p, vimScreen(nav), tc.keys...)).Cursor; got != tc.want {
			t.Fatalf("outline %v cursor=%d want %d", tc.keys, got, tc.want)
		}
	}
	folded := vimStep(t, p, vimScreen(nav), "h")
	r, _ := folded.Top().Page().FocusedRegion()
	if r.Nav().VisibleItems().Len() != 2 {
		t.Fatal("h did not fold the root")
	}
	opened := vimStep(t, p, folded, "l")
	r, _ = opened.Top().Page().FocusedRegion()
	if r.Nav().VisibleItems().Len() != 4 {
		t.Fatal("l did not reopen the root")
	}
	// Flat lists delegate h/l through the existing page focus capability.
	for _, key := range []string{"h", "l"} {
		flat := vimScreen(values.NewNav("flat", vimRows("alpha", "bravo")))
		cmd, ok := p.Actions().Evaluate(values.KeyEvent{Key: key, Text: key}, flat).Command()
		want := "page.focusLeft"
		if key == "l" {
			want = "page.focusRight"
		}
		if !ok || cmd.Verb != want {
			t.Fatalf("flat %s dispatched %q want %q", key, cmd.Verb, want)
		}
		vimStep(t, p, flat, key)
	}
}

func TestPrototypeMarkdownAndSpatialMotions(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	body := "# First\n\n" + strings.Repeat("paragraph line\n\n", 25) + "# Second\n\n" + strings.Repeat("next line\n\n", 25)
	markdown := values.NewRegion(values.RegionSpec{ID: "document", Kind: values.RegionMarkdown, ViewKey: "markdown", Markdown: body})
	start := values.NewScreen(values.NewPage(values.PageSpec{ID: "markdown", Regions: []values.Region{markdown}}), "", values.Size{Width: 80, Height: 24})
	start = vimStep(t, p, start, "f12")
	region, _ := start.Top().Page().FocusedRegion()
	height := region.MarkdownWindow().Height
	for _, tc := range []struct {
		down, up string
		want     int
	}{{"j", "k", 1}, {"ctrl+d", "ctrl+u", max(1, height/2)}, {"ctrl+f", "ctrl+b", height}, {"ctrl+e", "ctrl+y", 1}} {
		moved := vimStep(t, p, start, tc.down)
		r, _ := moved.Top().Page().FocusedRegion()
		if got := r.ScrollOffset(); got != tc.want {
			t.Fatalf("markdown %s offset=%d want %d", tc.down, got, tc.want)
		}
		restored := vimStep(t, p, moved, tc.up)
		r, _ = restored.Top().Page().FocusedRegion()
		if r.ScrollOffset() != 0 {
			t.Fatalf("markdown %s offset=%d", tc.up, r.ScrollOffset())
		}
	}
	for _, top := range [][]string{{"g", "g"}, {"0"}, {"^"}} {
		end := vimStep(t, p, start, "G")
		r, _ := end.Top().Page().FocusedRegion()
		if r.ScrollOffset() == 0 {
			t.Fatal("markdown G did not scroll")
		}
		r, _ = vimStep(t, p, end, top...).Top().Page().FocusedRegion()
		if r.ScrollOffset() != 0 {
			t.Fatalf("markdown %v offset=%d", top, r.ScrollOffset())
		}
	}
	block := vimStep(t, p, start, "}")
	r, _ := block.Top().Page().FocusedRegion()
	if r.ScrollOffset() == 0 {
		t.Fatal("markdown next block did not move")
	}
	r, _ = vimStep(t, p, block, "{").Top().Page().FocusedRegion()
	if r.ScrollOffset() != 0 {
		t.Fatalf("markdown previous block offset=%d", r.ScrollOffset())
	}
	left := values.NewRegion(values.RegionSpec{ID: "left", Kind: values.RegionList, ViewKey: "table", Nav: values.NewNav("left", vimRows("alpha"))})
	right := values.NewRegion(values.RegionSpec{ID: "right", Kind: values.RegionList, ViewKey: "table", Nav: values.NewNav("right", vimRows("beta"))})
	spatial := values.NewScreen(values.NewPage(values.PageSpec{ID: "spatial", Layout: "columns", Regions: []values.Region{left, right}}), "", values.Size{Width: 80, Height: 24})
	spatial = vimStep(t, p, spatial, "f12", "l")
	if spatial.Top().Page().FocusID() != "right" {
		t.Fatal("flat l did not focus the right region")
	}
	spatial = vimStep(t, p, spatial, "h")
	if spatial.Top().Page().FocusID() != "left" {
		t.Fatal("flat h did not focus the left region")
	}
}

func TestPrototypeWrappedMarkdownMotions(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"bottom", "blocks"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			_, p := openPrototypeStore(t)
			body := "STARTMARK " + strings.Repeat("wrapped words ", 110) + "FINALE"
			if scenario == "blocks" {
				body = "# OPENING\n\nPARASTART " + strings.Repeat("first paragraph words ", 90) + "\n\n# DESTINATION\n\nSECONDSTART " + strings.Repeat("second paragraph words ", 90) + "FINALE"
			}
			region := values.NewRegion(values.RegionSpec{ID: "wrapped", Kind: values.RegionMarkdown, ViewKey: "markdown", Markdown: body})
			screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "wrapped-page", Regions: []values.Region{region}}), "", values.Size{Width: 40, Height: 14})
			target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 40, Height: 14}}
			step := func(key string) values.Frame {
				t.Helper()
				event := values.KeyEvent{Key: key}
				if utf8.RuneCountInString(key) == 1 {
					event.Text = key
				}
				next, frame, _, err := p.Step(screen, event, target)
				if err != nil {
					t.Fatal(err)
				}
				screen = next
				return frame
			}
			initial := step("f12")
			first := "STARTMARK"
			if scenario == "blocks" {
				first = "OPENING"
			}
			if !strings.Contains(initial.String(), first) {
				t.Fatalf("initial Markdown fixture did not render %q:\n%s", first, initial.String())
			}
			if strings.Contains(initial.String(), "FINALE") {
				t.Fatal("fixture must wrap beyond the viewport")
			}
			if scenario == "bottom" {
				bottom := step("G")
				if !strings.Contains(bottom.String(), "FINALE") || strings.Contains(bottom.String(), "STARTMARK") {
					t.Fatalf("G must reveal the final wrapped line, got:\n%s", bottom.String())
				}
				r, _ := screen.Top().Page().FocusedRegion()
				if r.ScrollOffset() == 0 {
					t.Fatal("wrapped document retained zero offset")
				}
				return
			}
			paragraph := step("}")
			if !strings.Contains(paragraph.String(), "PARASTART") || strings.Contains(paragraph.String(), "OPENING") {
				t.Fatalf("next block must align the wrapped paragraph, got:\n%s", paragraph.String())
			}
			heading := step("}")
			if !strings.Contains(heading.String(), "DESTINATION") || strings.Contains(heading.String(), "PARASTART") {
				t.Fatalf("next block must reach the rendered heading after wrapped rows, got:\n%s", heading.String())
			}
			previous := step("{")
			if !strings.Contains(previous.String(), "PARASTART") || strings.Contains(previous.String(), "DESTINATION") {
				t.Fatalf("previous block must return to the wrapped paragraph, got:\n%s", previous.String())
			}
		})
	}
}

func TestPrototypePagePickerFilterKeepsOverlay(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	origin := commandCollection(t, p, mountPickerOrigin(t, p), "app.openTasks", nil)
	picker := vimStep(t, p, origin, "ctrl+p", "/", "p", "o", "r", "t", "a", "l", "ctrl+p", "ctrl+o")
	assertRouteLayer(t, picker, "page_picker", 1)
	input, ok := collectionRegion(t, picker).Input()
	if !ok || input.Value() != "portal" {
		t.Fatalf("shortcut changed the active filter: input=%q present=%t", input.Value(), ok)
	}
	if p.Actions().Evaluate(values.KeyEvent{Key: "ctrl+o"}, origin.UpdateFocusedRegion(func(r values.Region) values.Region {
		return r.OpenFilter()
	})).Ready() {
		t.Fatal("a base-page text input let the screen claim Ctrl+O")
	}
}

func TestPrototypePagePickerTrapsOuterKeys(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	origin := commandCollection(t, p, mountPickerOrigin(t, p), "app.openTasks", nil)
	picker := vimStep(t, p, origin, "ctrl+p")
	assertRouteLayer(t, picker, "page_picker", 1)
	for _, keys := range [][]string{
		{"ctrl+p"}, {"g", "p"}, {":"}, {"ctrl+o"},
	} {
		picker = vimStep(t, p, picker, keys...)
		assertRouteLayer(t, picker, "page_picker", 1)
	}
	if got := collectionRegion(t, picker).TypeBuffer(); !strings.Contains(got, ":") {
		t.Fatalf("the colon should stay in the page picker's key buffer: %q", got)
	}
	picker = vimStep(t, p, picker, "/")
	picker = vimStep(t, p, picker, "esc")
	assertRouteLayer(t, picker, "page_picker", 1)
	picker = commandCollection(t, p, picker, "app.openPagePicker", nil)
	assertRouteLayer(t, picker, "page_picker", 1)
	closed := vimStep(t, p, picker, "esc")
	assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)
	if closed.Tabs().Active() != origin.Tabs().Active() || closed.Top().Page().FocusID() != origin.Top().Page().FocusID() {
		t.Fatal("overlay shortcuts changed the background tab or focus")
	}
}

func TestPrototypeBindingHelpRunsSelectedBinding(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	origin := commandCollection(t, p, mountPickerOrigin(t, p), "app.openTasks", nil)
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{name: "submit filter", keys: []string{"?", "/"}},
		{name: "enter on row", keys: []string{"?", "g", "/"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			help := vimStep(t, p, origin, tc.keys...)
			assertRouteLayer(t, help, "help", 1)
			help = prototypeKey(t, p, help, "paste", "app.openThemePicker")
			row, ok := collectionRegion(t, help).Selected()
			if !ok || row.Field("verb").DisplayText() != "app.openThemePicker" {
				t.Fatalf("did not select the Theme Picker binding: %v", row.Raw())
			}
			help = vimStep(t, p, help, "enter")
			assertRouteLayer(t, help, "help", 1)
			if _, ok := collectionRegion(t, help).Input(); ok {
				t.Fatal("submitting the filter/search left the input open")
			}
			opened := vimStep(t, p, help, "enter")
			assertRouteLayer(t, opened, "theme_picker", 0)
			for _, toast := range opened.Notifications() {
				if toast.Tone == "error" {
					t.Errorf("invoking the binding produced an error toast: %s", toast.Message)
				}
			}
		})
	}
}

func TestReadlineQueryDraftAndPattern(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	base := listKeys(t, p, collectionFixture(t, p), "g", "f")
	terms := typeQueryBadgeFilter(t, p, base, "title")
	terms = listKeys(t, p, terms, "ctrl+a", "ctrl+f", "ctrl+d", "ctrl+h", "X")
	if draft := queryDraftAt(t, terms); draft.Terms() != "Xtle" || draft.TextEditor("", "", false).Cursor() != 1 {
		t.Fatalf("terms = %q @ %d", draft.Terms(), draft.TextEditor("", "", false).Cursor())
	}
	pattern := typeQueryBadgeFilter(t, p, base, "title")
	pattern = listKeys(t, p, pattern, "enter", "space", "ctrl+n", "l", "l", "space")
	pattern = prototypeKey(t, p, pattern, "paste", "a界 c")
	pattern = listKeys(t, p, pattern, "home", "ctrl+f", "ctrl+k", "ctrl+y", "home", "ctrl+d")
	if draft := queryDraftAt(t, pattern); !draft.EditingPattern() || draft.PatternText() != "界 c" || draft.TextEditor("", "", true).Cursor() != 0 {
		t.Fatalf("pattern = %q @ %d, editing = %v", draft.PatternText(), draft.TextEditor("", "", true).Cursor(), draft.EditingPattern())
	}
}

func TestCompletionReadlineNavigationAndAccept(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	var submitted string
	choices := []values.CompletionChoice{{Value: "Ada", Label: "Ada"}, {Value: "Alba", Label: "Alba"}, {Value: "Alfred", Label: "Alfred"}}
	input := values.NewTextInput("line", "Line", "@", "insert", func(rs values.RunState, text string) values.RunState {
		submitted = text
		return rs
	}, nil).WithCompletion(false, "@", func(q values.CompletionQuery) []values.CompletionChoice {
		var matches []values.CompletionChoice
		for _, choice := range choices {
			if strings.HasPrefix(choice.Label, q.Text) {
				matches = append(matches, choice)
			}
		}
		return matches
	}).WithAcceptSubmits(true)
	base := vimScreen(values.NewNav("rows", vimRows("alpha"))).UpdateFocusedRegion(func(r values.Region) values.Region { return r.WithInput(input) })
	screen := vimStep(t, p, base, "ctrl+p")
	current, _ := collectionRegion(t, screen).Input()
	if _, active := current.Completions(); active != 2 {
		t.Fatalf("ctrl+p highlighted %d, want 2", active)
	}
	screen = vimStep(t, p, screen, "down", "ctrl+n", "up", "ctrl+n", "A", "l")
	current, _ = collectionRegion(t, screen).Input()
	if got, active := current.Completions(); len(got) != 2 || active != 0 {
		t.Fatalf("filtered completions = %v @ %d", got, active)
	}
	screen = vimStep(t, p, screen, "b", "enter")
	current, _ = collectionRegion(t, screen).Input()
	if current.Value() != "@Alba" || submitted != "@Alba" {
		t.Fatalf("value = %q; submitted = %q", current.Value(), submitted)
	}
}

func TestTextInputReadlineLineBreakBindings(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	base := vimScreen(values.NewNav("rows", vimRows("alpha"))).UpdateFocusedRegion(func(r values.Region) values.Region {
		return r.WithInput(values.NewTextInput("line", "Line", "α", "insert", nil, nil))
	})
	screen := vimStep(t, p, base, "shift+enter", "b", "alt+enter", "c")
	current, _ := collectionRegion(t, screen).Input()
	if current.Value() != "α\nb\nc" {
		t.Fatalf("multiline = %q", current.Value())
	}
}

func TestReadlineMultiSelectInstantFilter(t *testing.T) {
	t.Parallel()
	h := newConfigEditorHarness(t)
	setSetting(t, h.proto, "list.typeBuffer.mode", "instant-filter")
	ref := values.Ref{Kind: "binding", ID: "readline-multi"}
	if _, err := h.proto.Config().Create(ref.Kind, values.Map{
		"id": ref.ID, "nounKind": "app", "keys": []string{"f23"}, "verb": "app.help",
		"exceptModes": []string{"browse"},
	}); err != nil {
		t.Fatal(err)
	}
	h.selectRecord(ref)
	h.edit("exceptModes")
	h.filter("txr")
	for _, key := range []string{"ctrl+a", "ctrl+f", "ctrl+d", "e", "end", "m"} {
		h.key(key)
	}
	if got := h.region().Nav().Filter().Query; got != "term" {
		t.Fatalf("edited filter = %q", got)
	}
	h.key("ctrl+w")
	if got := h.region().Nav().Filter().Query; got != "" {
		t.Fatalf("killed filter = %q", got)
	}
	h.key("ctrl+y")
	if got := h.region().Nav().Filter().Query; got != "term" {
		t.Fatalf("yanked filter = %q", got)
	}
	h.pickValue("terminal", "tab")
	h.key("enter")
	h.assertSaved(ref, "exceptModes", []any{"browse", "terminal"})
}
