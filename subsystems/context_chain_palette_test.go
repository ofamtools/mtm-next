package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

var mixedKinds = []string{"lane", "task", "pane", "note", "document"}

func mixedScreen(t *testing.T, proto *subsystems.Prototype, kind values.RegionKind) values.Screen {
	t.Helper()
	var records []values.Record
	for _, noun := range mixedKinds {
		rec, err := proto.Records().Create(noun, values.Map{"title": "Example " + noun})
		if err != nil {
			t.Fatalf("create %s: %v", noun, err)
		}
		records = append(records, rec)
	}
	region := values.NewRegion(values.RegionSpec{
		ID: "mixed/list", Kind: kind, ViewKey: "table",
		Nav: values.NewNav("Mixed nouns", values.NewRecordSet(records, proto.Records().Reader())),
	})
	page := values.NewPage(values.PageSpec{ID: "mixed", Title: "Mixed nouns", Regions: []values.Region{region}})
	return proto.UI().Mount(page)
}

func prototypeKey(t *testing.T, proto *subsystems.Prototype, screen values.Screen, key, text string) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 30}}
	next, _, _, err := proto.Step(screen, values.KeyEvent{Key: key, Text: text}, target)
	if err != nil {
		t.Fatalf("step %q: %v", key, err)
	}
	return next
}

func assertMixedContext(t *testing.T, proto *subsystems.Prototype, screen values.Screen, noun string) {
	t.Helper()
	want := []string{noun, "list", "page", "screen", "app"}
	eval := proto.Actions().Evaluate(values.KeyEvent{}, screen)
	var scopes []string
	for _, obj := range eval.Chain().Path() {
		scopes = append(scopes, obj.NounKind())
	}
	if !slices.Equal(scopes, want) {
		t.Fatalf("responder chain %v, want %v", scopes, want)
	}
	tree := proto.UI().Project(screen)
	var frames []string
	for _, frame := range tree.ContextChain() {
		frames = append(frames, frame.Scope)
	}
	if !slices.Equal(frames, want) {
		t.Fatalf("view chain %v, want %v", frames, want)
	}
	selected := eval.Chain().Path()[0].Ref()
	frame := tree.ContextChain()[0]
	if frame.Subject == nil || frame.Subject.ID != selected.ID || frame.Subject.Kind != selected.Kind {
		t.Errorf("view subject %+v, want %s", frame.Subject, selected)
	}
}

func assertHelpOrder(t *testing.T, proto *subsystems.Prototype, screen values.Screen, noun string) {
	t.Helper()
	eval := proto.Actions().Evaluate(values.KeyEvent{Key: "?"}, screen)
	bindings := eval.Help()
	if len(bindings) < 2 || bindings[0].Depth != 0 || bindings[0].Capability.Owner.Kind != noun ||
		bindings[len(bindings)-1].Capability.Owner.Kind != "app" {
		t.Fatalf("Help bindings do not run from %s to app: %+v", noun, bindings)
	}

	overlay := prototypeKey(t, proto, screen, "?", "")
	page := overlay.Top().Page()
	region, _ := page.FocusedRegion()
	if page.Route().View != "help" || region.Kind() != values.RegionList || region.ViewKey() != "table" {
		t.Fatalf("expected help table, got %s with %s/%s", page.Route().View, region.Kind(), region.ViewKey())
	}
	rows := region.Nav().VisibleItems().Items()
	if len(rows) != len(bindings) {
		t.Fatalf("help has %d rows for %d active bindings", len(rows), len(bindings))
	}
	path := eval.Chain().Path()
	for i, binding := range bindings {
		row := rows[i]
		kind := path[binding.Depth].NounKind()
		wantScope := strings.ToUpper(kind[:1]) + kind[1:]
		if row.Kind() != "binding" || row.Field("scope").DisplayText() != wantScope ||
			row.Field("verb").DisplayText() != binding.Rule.Verb || row.Field("owner").DisplayText() != binding.Capability.Owner.String() {
			t.Fatalf("help row %d = %s %v, want binding %+v", i, row.Kind(), row.Raw(), binding)
		}
	}
}

func TestMixedNounContextAndHelpFollowFocus(t *testing.T) {
	t.Parallel()
	for _, kind := range []values.RegionKind{values.RegionList, values.RegionNav} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			_, proto := openPrototypeStore(t)
			screen := mixedScreen(t, proto, kind)
			for i, noun := range mixedKinds {
				assertMixedContext(t, proto, screen, noun)
				if i < 2 {
					assertHelpOrder(t, proto, screen, noun)
				}
				if i < len(mixedKinds)-1 {
					screen = prototypeKey(t, proto, screen, "j", "")
				}
			}
			screen = prototypeKey(t, proto, screen, "k", "")
			assertMixedContext(t, proto, screen, "note")
		})
	}
}

func paletteRegion(t *testing.T, screen values.Screen) values.Region {
	t.Helper()
	if screen.Top().Z() != 1 || screen.Top().Page().Title() != "Command Palette" {
		t.Fatalf("palette did not open as an ordinary overlay: %s", screen.FormatSummary())
	}
	region, ok := screen.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("command palette has no focused list")
	}
	return region
}

func assertPaletteComplete(t *testing.T, proto *subsystems.Prototype, origin values.Screen, region values.Region) {
	t.Helper()
	var names []string
	for _, row := range region.Nav().Items().Items() {
		names = append(names, row.Field("verb").DisplayText())
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
	}
	chain := proto.Actions().Evaluate(values.KeyEvent{}, origin).Chain()
	for _, responder := range chain.Path() {
		kind := responder.NounKind()
		for _, cap := range responder.Capabilities() {
			canonical := ""
			switch cap.Name {
			case kind + ".archive":
				canonical = "record.archive"
			case "record.prop.set":
				canonical = "record.set"
			case "record.prop.cycle":
				canonical = "record.cycle"
			}
			if !seen[cap.Name] && (canonical == "" || !seen[canonical]) {
				t.Errorf("live capability %q omitted", cap.Name)
			}
		}
	}
	for _, spec := range proto.Catalog().Open().AllVerbs() {
		if !seen[spec.ID] {
			t.Errorf("catalog verb %q omitted", spec.ID)
		}
	}
	order := []string{"record.set", "list.down", "page.focusNext", "app.help"}
	for i := range order[1:] {
		if slices.Index(names, order[i]) >= slices.Index(names, order[i+1]) {
			t.Errorf("palette order for %s and %s does not match the responder chain", order[i], order[i+1])
		}
	}
}

func TestCommandPaletteRunsCatalogAndLiveCommands(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	_, err := proto.Catalog().Open().RegisterVerb(values.VerbSpec{
		ID: "test.goTwoRows", Description: "Jump two rows",
		ComposedOf: []values.StepSpec{{Verb: "list.down", Args: values.Args{"count": 2}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	palette := prototypeKey(t, proto, origin, ":", "")
	assertPaletteComplete(t, proto, origin, paletteRegion(t, palette))

	palette = prototypeKey(t, proto, palette, "/", "")
	palette = prototypeKey(t, proto, palette, "paste", "test.goTwoRows")
	items := paletteRegion(t, palette).Nav().VisibleItems()
	if item, selected := items.First(); !selected || items.Len() != 1 || item.Field("verb").DisplayText() != "test.goTwoRows" {
		t.Fatalf("live filter produced %d results instead of only test.goTwoRows", items.Len())
	}
	next := prototypeKey(t, proto, palette, "enter", "")
	if next.Top().Z() != 1 {
		t.Fatalf("first Enter closed palette instead of committing filter on filtered list: %s", next.FormatSummary())
	}
	next = prototypeKey(t, proto, next, "enter", "")
	if next.Top().Z() != 0 {
		t.Fatalf("second Enter did not execute and close the palette: %s", next.FormatSummary())
	}
	assertMixedContext(t, proto, next, "pane")
}

func TestCommandPaletteAcceptsRequiredArguments(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	source, _ := origin.Top().Page().FocusedRegion()
	record, _ := source.Selected()
	screen := prototypeKey(t, proto, origin, ":", "")
	screen = prototypeKey(t, proto, screen, "/", "")
	screen = prototypeKey(t, proto, screen, "paste", "record.set")
	screen = prototypeKey(t, proto, screen, "enter", "")
	if screen.Top().Z() != 1 {
		t.Fatalf("first Enter closed palette instead of committing filter: %s", screen.FormatSummary())
	}
	screen = prototypeKey(t, proto, screen, "enter", "")
	if screen.Top().Z() != 2 {
		t.Fatalf("required arguments did not open a standard overlay: %s", screen.FormatSummary())
	}
	// Structured form focuses the first missing required param ("field"), then "value", then Submit.
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "paste", "title")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "j", "")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "paste", "Edited by palette")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "j", "")
	screen = prototypeKey(t, proto, screen, "enter", "")
	loaded, err := proto.Records().Load(record.Ref())
	if err != nil || loaded.Title() != "Edited by palette" || screen.Top().Z() != 0 {
		t.Fatalf("command did not edit the original record and restore its surface: title=%q err=%v %s", loaded.Title(), err, screen.FormatSummary())
	}
	region, _ := screen.Top().Page().FocusedRegion()
	updated, _ := region.Selected()
	if updated.Ref() != record.Ref() || updated.Title() != loaded.Title() || region.Nav().Window().Cursor != source.Nav().Window().Cursor {
		t.Errorf("mounted record and cursor drifted after editing: title=%q ref=%s cursor=%d", updated.Title(), updated.Ref(), region.Nav().Window().Cursor)
	}
}

func TestCommandPaletteShowsRealBoundKeysAndEmptyForUnbound(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	palette := prototypeKey(t, proto, origin, ":", "")
	region := paletteRegion(t, palette)

	byVerb := map[string]string{}
	for _, rec := range region.Nav().Items().Items() {
		verb := rec.Field("verb").DisplayText()
		if _, exists := byVerb[verb]; !exists {
			byVerb[verb] = rec.Field("keys").DisplayText()
		}
	}
	for verb, wantSub := range map[string]string{
		"app.help":           "?",
		"app.confirmQuit":    "ctrl+q",
		"query.filter":       "g f",
		"list.down":          "j",
		"app.openPagePicker": "g p",
	} {
		if got, ok := byVerb[verb]; !ok || !slices.Contains(splitComma(got), wantSub) {
			t.Errorf("palette keys for %s = %q (present=%t), want %q", verb, got, ok, wantSub)
		}
	}
	if got, ok := byVerb["app.quit"]; !ok || got != "" {
		t.Errorf("unbound verb app.quit keys = %q (present=%t), want empty string", got, ok)
	}

	// Also verify the projected picker table renders real keys in the badge column (and "" for unbound).
	for verb, want := range map[string]string{
		"app.help":     "?",
		"query.filter": "g f",
		"app.quit":     "",
	} {
		filtered := prototypeKey(t, proto, palette, "/", "")
		filtered = prototypeKey(t, proto, filtered, "paste", verb)
		fRegion := paletteRegion(t, filtered)
		table := tableNode(t, proto, filtered, fRegion.ID())
		cols, _ := table.props["columns"].([]string)
		if !slices.Equal(cols, []string{"Command", "Description", "Keys"}) {
			t.Fatalf("palette columns = %v, want [Command Description Keys]", cols)
		}
		var badge string
		var found bool
		for _, row := range collectionTableRows(t, table) {
			if len(row.Cells) == 3 && strings.Contains(row.Cells[1], verb) {
				badge, found = row.Cells[2], true
				break
			}
		}
		if !found || badge != want {
			t.Errorf("rendered palette badge for %s = %q (found=%t), want %q", verb, badge, found, want)
		}
	}
}

func splitComma(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			part := s[start:i]
			for len(part) > 0 && part[0] == ' ' {
				part = part[1:]
			}
			for len(part) > 0 && part[len(part)-1] == ' ' {
				part = part[:len(part)-1]
			}
			out = append(out, part)
			start = i + 1
		}
	}
	return out
}
