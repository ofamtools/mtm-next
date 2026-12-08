package subsystems_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestExplorerPreviewsUnifiedPeerNouns(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	// Open Explorer through the real app capability so explorerKinds() populates all peer nouns.
	origin := mixedScreen(t, proto, values.RegionList)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 32}}
	screen, frame, effects, err := proto.Step(origin, values.KeyEvent{Key: "3", Text: "3"}, target)
	if err != nil {
		t.Fatalf("open explorer: %v", err)
	}
	if got := screen.ActiveRoute().View; got != "explorer" {
		t.Fatalf("active view = %q, want explorer", got)
	}
	settleAll := func(s values.Screen, fx []values.Effect) (values.Screen, values.Frame) {
		t.Helper()
		var f values.Frame
		for _, eff := range fx {
			if eff.Kind != values.EffectPreviewSettle {
				continue
			}
			var stepErr error
			s, f, _, stepErr = proto.Step(s, eff.AsSettleEvent(), target)
			if stepErr != nil {
				t.Fatalf("settle %s: %v", eff.Ref.Kind, stepErr)
			}
		}
		return s, f
	}
	screen, frame = settleAll(screen, effects)

	nouns, ok := screen.Top().Page().RegionByID("explorer/nouns")
	if !ok {
		t.Fatal("missing explorer/nouns region")
	}
	rows := nouns.Nav().VisibleItems().Items()

	for _, wantKind := range []string{"verb", "noun", "setting"} {
		idx := slices.IndexFunc(rows, func(r values.Record) bool { return r.NamedKind() == wantKind })
		if idx < 0 {
			t.Fatalf("explorer/nouns missing peer noun %q", wantKind)
		}
		wantCount := values.Args(rows[idx].Raw()).Int("count", 0)
		if wantCount <= 0 {
			t.Fatalf("explorer/nouns reported count=%d for %q, want > 0", wantCount, wantKind)
		}

		// Move cursor to wantKind in explorer/nouns.
		for {
			curRegion, _ := screen.Top().Page().RegionByID("explorer/nouns")
			cur := curRegion.Nav().Window().Cursor
			if cur == idx {
				break
			}
			key := "j"
			if cur > idx {
				key = "k"
			}
			var stepFx []values.Effect
			screen, frame, stepFx, err = proto.Step(screen, values.KeyEvent{Key: key, Text: key}, target)
			if err != nil {
				t.Fatalf("move to %s: %v", wantKind, err)
			}
			effects = stepFx
		}
		// Trigger preview sync and settle for the selected noun.
		screen, frame = settleAll(screen, effects)
		preview, ok := screen.Top().Page().RegionByID("explorer/preview")
		if !ok {
			t.Fatal("missing explorer/preview region")
		}
		if preview.PreviewKind() != wantKind {
			// If cursor was already on wantKind (e.g. verb at row 0), ensure settled state matches.
			t.Fatalf("preview kind = %q, want %q", preview.PreviewKind(), wantKind)
		}
		items := preview.Nav().Items()
		if items.Len() == 0 || items.TotalItems() != wantCount {
			t.Fatalf("%s preview settled with len=%d total=%d, want non-zero matching noun count %d",
				wantKind, items.Len(), items.TotalItems(), wantCount)
		}
		plain := rendering.StripEscapes(frame.String())
		if strings.Contains(plain, "· 0 total") || strings.Contains(plain, "No records yet") {
			t.Fatalf("%s preview frame falsely rendered empty state:\n%s", wantKind, plain)
		}
	}
}

func TestResizeReflowImmediateSingleFrameCollectionQueryModal(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{
		"title":               "Verify single-frame resize reflow",
		"agentDispatchedAt":   "2026-12-08T05:00:00Z",
		"agentDispatchedPane": values.Ref{Kind: "pane", ID: "pane-1"},
	}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	target120 := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 38}}
	target80 := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 80, Height: 23}}

	// Open Collection Query Modal ('g', 'f') at 120x38.
	screen, _, _, err = proto.Step(screen, values.LayoutEvent{}, target120)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"g", "f"} {
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: k, Text: k}, target120)
		if err != nil {
			t.Fatalf("key %q: %v", k, err)
		}
	}
	if screen.Top().Z() != 1 || screen.Top().Page().Title() != "Collection Query" {
		t.Fatalf("expected Collection Query modal at Z=1, got %s", screen.FormatSummary())
	}
	if screen.Size() != target120.Size {
		t.Fatalf("screen size before resize = %+v, want %+v", screen.Size(), target120.Size)
	}

	// Resize directly from 120x38 to 80x23 in a single LayoutEvent turn.
	resized, frame, _, err := proto.Step(screen, values.LayoutEvent{}, target80)
	if err != nil {
		t.Fatalf("resize 120x38 -> 80x23: %v", err)
	}
	if resized.Size() != target80.Size || frame.Size() != target80.Size {
		t.Fatalf("resized size = screen:%+v frame:%+v, want %+v", resized.Size(), frame.Size(), target80.Size)
	}

	plain := rendering.StripEscapes(frame.String())
	for _, want := range []string{"#f", "#s", "#g", "#v", "Ctrl+R reset", "Ctrl+X clear"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("80x23 single-frame resize clipped %q:\n%s", want, plain)
		}
	}

	// Verify no duplicate checkbox labels (e.g. duplicate "[ ] Agent dispatched" badges).
	checkboxRe := regexp.MustCompile(`\[[ ✓]\]\s+([^│┃\[]+)`)
	seenBadges := map[string]int{}
	for _, line := range strings.Split(plain, "\n") {
		for _, match := range checkboxRe.FindAllStringSubmatch(line, -1) {
			label := strings.TrimSpace(match[1])
			if label == "" {
				continue
			}
			seenBadges[label]++
			if seenBadges[label] > 1 {
				t.Fatalf("duplicate checkbox badge %q rendered on 80x23 first resize frame:\n%s", label, plain)
			}
		}
	}
}

func TestPortalLeftRailNonColorFocusGlyph(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPortalPane(t, proto, "alpha")
	h := mountPortalV2(t, proto)

	navLines := func(frame values.Frame) []string {
		rect, ok := frame.Layout().InnerRectOf("z0/portal/nav/view")
		if !ok {
			t.Fatal("missing z0/portal/nav/view layout rect")
		}
		lines := frame.Lines()
		var out []string
		for y := rect.Y; y < rect.Y+rect.H && y < len(lines); y++ {
			rs := []rune(rendering.StripEscapes(lines[y]))
			if rect.X >= len(rs) {
				continue
			}
			end := min(len(rs), rect.X+rect.W)
			out = append(out, string(rs[rect.X:end]))
		}
		return out
	}

	// Focused left rail: initial selection ("⌂ Home") shows "▸ ", inactive selectable rows show "  ".
	lines := navLines(h.frame)
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "▸ ⌂ Home") }) {
		t.Fatalf("focused Portal nav missing '▸ ⌂ Home' glyph:\n%s", strings.Join(lines, "\n"))
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "  [ Filter ]") }) {
		t.Fatalf("inactive Portal nav row missing aligned '  ' prefix:\n%s", strings.Join(lines, "\n"))
	}

	// Move cursor up once to "● Live": glyph tracks the cursor cleanly.
	h.key("k")
	lines = navLines(h.frame)
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "  ⌂ Home") }) {
		t.Fatalf("previous row did not clear '▸ ' after moving up:\n%s", strings.Join(lines, "\n"))
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "▸ ● Live") }) {
		t.Fatalf("newly focused row '● Live' missing '▸ ' glyph:\n%s", strings.Join(lines, "\n"))
	}

	// Move focus out of Portal nav (Tab): selected row retains unfocused non-color glyph "› " and clears "▸ ".
	h.key("tab")
	lines = navLines(h.frame)
	if slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "▸ ") }) {
		t.Fatalf("unfocused Portal nav still rendered focused '▸ ' glyph:\n%s", strings.Join(lines, "\n"))
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "› ● Live") }) {
		t.Fatalf("unfocused Portal nav selected row missing '› ' glyph:\n%s", strings.Join(lines, "\n"))
	}
}

func TestCommandPaletteDedupAndSafeRowZero(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task, err := proto.Records().Create("task", values.Map{"title": "Protect me from accidental archive"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)

	palette := prototypeKey(t, proto, origin, ":", "")
	rows := paletteRegion(t, palette).Nav().Items().Items()
	if len(rows) == 0 {
		t.Fatal("command palette opened empty")
	}

	// Collect all live task-scoped rows at the top of the palette.
	var taskVerbs []string
	var recordArchiveKeys string
	for _, row := range rows {
		owner := row.Field("owner").DisplayText()
		if !strings.HasPrefix(owner, "task:") {
			break
		}
		verb := row.Field("verb").DisplayText()
		taskVerbs = append(taskVerbs, verb)
		if verb == "record.archive" {
			recordArchiveKeys = row.Field("keys").DisplayText()
		}
	}
	if len(taskVerbs) == 0 {
		t.Fatalf("expected live task-scoped verbs at top of palette, row 0 = %q (owner=%q)",
			rows[0].Title(), rows[0].Field("owner").DisplayText())
	}

	// Duplicate aliases must not appear on the live subject rows.
	for _, dup := range []string{"task.archive", "record.prop.set", "record.prop.cycle"} {
		if slices.Contains(taskVerbs, dup) {
			t.Errorf("live task rows still include duplicate alias %q: %v", dup, taskVerbs)
		}
	}
	// Canonical counterparts remain present with merged bound keys.
	for _, canonical := range []string{"record.archive", "record.set", "record.cycle"} {
		if !slices.Contains(taskVerbs, canonical) {
			t.Errorf("live task rows missing canonical verb %q: %v", canonical, taskVerbs)
		}
	}
	if !slices.Contains(splitComma(recordArchiveKeys), "D") {
		t.Errorf("canonical record.archive lost bound key 'D': got %q", recordArchiveKeys)
	}

	// Row 0 must be safe & non-destructive; record.archive must sort after safe open/edit/toggle verbs.
	if rows[0].Field("verb").DisplayText() != "route.open" {
		t.Errorf("palette row 0 = %q (%q), want safe non-destructive route.open (task verbs: %v)", rows[0].Title(), rows[0].Field("verb").DisplayText(), taskVerbs)
	}
	archiveIdx := slices.Index(taskVerbs, "record.archive")
	for _, safe := range []string{"route.open", "ui.openDetails", "record.star", "record.pin", "record.set"} {
		safeIdx := slices.Index(taskVerbs, safe)
		if safeIdx < 0 || safeIdx >= archiveIdx {
			t.Errorf("expected safe verb %q (idx=%d) before record.archive (idx=%d) in %v", safe, safeIdx, archiveIdx, taskVerbs)
		}
	}

	// Pressing ':' then 'Enter' immediately must NOT archive the task!
	afterEnter := prototypeKey(t, proto, palette, "enter", "")
	if afterEnter.Top().Z() != 0 {
		t.Fatalf("Enter on palette row 0 left overlay open: %s", afterEnter.FormatSummary())
	}
	reloaded, err := proto.Records().Load(task.Ref())
	if err != nil {
		t.Fatalf("reload task: %v", err)
	}
	if got := reloaded.Field("archiveStatus").DisplayText(); got != "active" {
		t.Fatalf("':' + Enter archived the focused task! archiveStatus = %q, want active", got)
	}
}
