package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

var contextPreviewTarget = values.RenderTarget{
	Surface: values.SurfaceTerminal,
	Size:    values.Size{Width: 168, Height: 40},
}

const (
	contextPreviewBefore = "BeforeAnchor "
	contextPreviewAfter  = " AfterAnchor"
)

func contextPreviewResponse(name, term string) string {
	return "## " + name + " opening\n\n" +
		"```\n" + strings.Repeat("Earlier response line\n", 42) + "```\n\n" +
		contextPreviewBefore + term + contextPreviewAfter + "\n\n" +
		"```\n" + strings.Repeat("Later response line\n", 42) + "```\n\n" +
		"Closing remarks for " + name + "."
}

func contextPreviewStep(t *testing.T, p *subsystems.Prototype, screen values.Screen, ev values.InputEvent) (values.Screen, values.Frame) {
	t.Helper()
	next, frame, _, err := p.Step(screen, ev, contextPreviewTarget)
	if err != nil {
		t.Fatal(err)
	}
	return next, frame
}

func selectContextPreview(t *testing.T, p *subsystems.Prototype, screen values.Screen, ref values.Ref) (values.Screen, values.Frame) {
	t.Helper()
	nav := collectionRegion(t, screen).Nav()
	rows := nav.VisibleItems().Items()
	position := slices.IndexFunc(rows, func(rec values.Record) bool { return rec.Ref() == ref })
	if position < 0 {
		t.Fatalf("%s missing from %s", ref, screen.ActiveRoute().Key())
	}
	var frame values.Frame
	screen, frame = contextPreviewStep(t, p, screen, values.LayoutEvent{})
	key := "j"
	distance := position - nav.Window().Cursor
	if distance < 0 {
		key, distance = "k", -distance
	}
	for range distance {
		screen, frame = contextPreviewStep(t, p, screen, values.KeyEvent{Key: key, Text: key})
	}
	if rec, ok := collectionRegion(t, screen).Selected(); !ok || rec.Ref() != ref {
		t.Fatalf("%s selected %s, want %s", screen.ActiveRoute().Key(), rec.Ref(), ref)
	}
	return screen, frame
}

func contextPreviewMarkdown(t *testing.T, p *subsystems.Prototype, screen values.Screen, follower string, ref values.Ref) (string, values.Args) {
	t.Helper()
	host := classicPageRegion(t, screen, follower)
	child, ok := host.InnerTabs().ActivePage()
	if !ok || child.Route().View != "context_item" || child.Route().Ref == nil || *child.Route().Ref != ref {
		t.Fatalf("preview route = %+v, want context_item for %s", child.Route(), ref)
	}
	prefix := values.InnerRegionPrefix(values.RegionNodeID(screen.Top().Z(), host.ID()))
	tree := p.UI().Project(screen)
	if warnings := tree.Warnings(); len(warnings) > 0 {
		t.Fatalf("projecting preview: %v", warnings)
	}
	for _, node := range tree.Nodes() {
		if !strings.HasPrefix(node.ID, prefix) || node.Kind != "scroll" || len(node.Children) == 0 {
			continue
		}
		if node.Children[0].Kind == "markdown" {
			return node.ID, values.Args(node.Children[0].Props)
		}
	}
	t.Fatalf("no Markdown viewport in preview for %s", ref)
	return "", nil
}

func assertContextPreviewTone(t *testing.T, p *subsystems.Prototype, frame values.Frame, term, tone string) {
	t.Helper()
	style := p.Rendering().Resolve(contextPreviewTarget.Theme).Tone(tone)
	fg, bg := sgrRGB(t, "38", style.Fg), sgrRGB(t, "48", style.Bg)
	for _, line := range frame.Lines() {
		if !strings.Contains(rendering.StripEscapes(line), contextPreviewBefore+term+contextPreviewAfter) {
			continue
		}
		var sgr string
		found := false
		for _, run := range previewLineTokens.FindAllString(line, -1) {
			if strings.HasPrefix(run, "\x1b[") {
				sgr = run
				continue
			}
			colored := strings.Contains(sgr, fg+";") && strings.Contains(sgr, ";"+bg)
			if strings.Contains(run, term) {
				found = colored && (!style.Bold || strings.HasPrefix(sgr, "\x1b[1;"))
			}
			if colored && (strings.Contains(run, contextPreviewBefore) || strings.Contains(run, contextPreviewAfter)) {
				t.Errorf("surrounding prose took highlight tone %q in %q", tone, line)
			}
		}
		if !found {
			t.Fatalf("%q lacks %q foreground and background in %q", term, tone, line)
		}
		return
	}
	t.Fatalf("viewport did not reveal the source line for %q:\n%s", term, rendering.StripEscapes(frame.String()))
}

func openContextIndex(t *testing.T, p *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "context"}})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func relateContextPreview(t *testing.T, item, turn values.Record) {
	t.Helper()
	if _, err := item.Relate("spawnedBy", turn.Ref()); err != nil {
		t.Fatal(err)
	}
}

func TestContextSourcePreviewIndexes(t *testing.T) {
	_, p := openPrototypeStore(t)
	const when = "2026-12-11T08:42:31Z"

	direct := mustCreate(t, p.Records(), "context", values.Map{"title": "Direct reference", "value": "direct-anchor"})
	directBody := contextPreviewResponse("Direct", "direct-anchor")
	turn := mustCreate(t, p.Records(), "turn", values.Map{
		"title": "Direct turn", "response": directBody,
		"prompt": "Different prompt", "harness": "antigravity", "startedAt": when,
	})
	relateContextPreview(t, direct, turn)

	occurrence := mustCreate(t, p.Records(), "context", values.Map{"title": "Occurrence reference", "value": "card-anchor"})
	cardBody := contextPreviewResponse("Answer", "card-anchor")
	root := values.Map{"kind": "vstack", "children": []values.Map{
		{"kind": "card", "title": "Unrelated card", "props": values.Map{"text": "Some other answer"}},
		{"kind": "card", "title": "Matching Q&A", "children": []values.Map{
			{"kind": "text", "props": values.Map{"text": "The original question"}},
			{"kind": "markdown", "props": values.Map{"markdown": cardBody}},
		}},
	}}
	page := mustCreate(t, p.Records(), "ui.page", values.Map{"title": "Multi-card Q&A", "root": root})
	mustCreate(t, p.Records(), "context.occurrence", values.Map{
		"title": "card-anchor", "context": occurrence.Ref(), "of": page.Ref(), "source": "response", "at": when,
	})

	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Source pane"})
	otherPane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Other pane"})
	sibling := mustCreate(t, p.Records(), "context", values.Map{
		"title": "Sibling reference", "value": "sibling-anchor", "pane": pane.Ref(), "lastSeenAt": when,
	})
	siblingBody := contextPreviewResponse("Closest", "sibling-anchor")
	mustCreate(t, p.Records(), "turn", values.Map{
		"title": "Closest matching turn", "response": siblingBody,
		"pane": pane.Ref(), "endedAt": "2026-12-11T08:42:30Z",
	})
	for _, decoy := range []values.Map{
		{"title": "Exact time, other pane", "pane": otherPane.Ref(), "endedAt": when, "response": "Wrong pane sibling-anchor"},
		{"title": "Farther matching turn", "pane": pane.Ref(), "endedAt": "2026-12-11T09:42:31Z", "response": "Farther turn sibling-anchor"},
		{"title": "Exact time, missing value", "pane": pane.Ref(), "endedAt": when, "response": "Nonmatching direct source"},
	} {
		candidate := mustCreate(t, p.Records(), "turn", decoy)
		if decoy["response"] == "Nonmatching direct source" {
			relateContextPreview(t, sibling, candidate)
		}
	}

	for _, view := range []struct {
		name, follower string
	}{
		{"index", "noun.detail"},
		{"classic_context_index", "detail"},
	} {
		t.Run(view.name, func(t *testing.T) {
			screen := openContextIndex(t, p)
			if view.name == "classic_context_index" {
				screen = commandCollection(t, p, mountPickerOrigin(t, p), "page.openAsOverlay", values.Args{"page": view.name})
				assertRouteLayer(t, screen, view.name, 1)
			}
			for _, source := range []struct {
				name           string
				item           values.Record
				wants, rejects []string
			}{
				{"direct", direct, []string{directBody, "> Source: Turn · antigravity · " + when + "\n\n"}, []string{"Different prompt"}},
				{"occurrence", occurrence, []string{cardBody, "Matching Q&A", "The original question"}, []string{"Unrelated card", "Some other answer"}},
				{"sibling", sibling, []string{siblingBody}, []string{"Farther turn sibling-anchor", "Wrong pane sibling-anchor", "Nonmatching direct source"}},
			} {
				t.Run(source.name, func(t *testing.T) {
					var frame values.Frame
					screen, frame = selectContextPreview(t, p, screen, source.item.Ref())
					scrollID, props := contextPreviewMarkdown(t, p, screen, view.follower, source.item.Ref())
					term := source.item.Field("value").DisplayText()
					content := props.String("markdown", "")
					for _, want := range source.wants {
						if !strings.Contains(content, want) {
							firstLine, _, _ := strings.Cut(want, "\n")
							t.Errorf("full source beginning with %q is missing", firstLine)
						}
					}
					for _, unwanted := range source.rejects {
						if strings.Contains(content, unwanted) {
							t.Errorf("unrelated content %q in source preview", unwanted)
						}
					}
					if props.String("highlight", "") != term || props.String("highlightTone", "") != "search.current" {
						t.Fatalf("unexpected highlighting props: term=%q tone=%q", props.String("highlight", ""), props.String("highlightTone", ""))
					}
					list := collectionRegion(t, screen)
					listRect, haveList := frame.Layout().RectOf(values.RegionNodeID(screen.Top().Z(), list.ID()))
					sourceRect, haveSource := frame.Layout().RectOf(scrollID)
					if !haveList || !haveSource || sourceRect.X < listRect.X+listRect.W {
						t.Fatalf("source preview is not to the right of the list: list=%+v source=%+v", listRect, sourceRect)
					}
					if geometry, ok := frame.Layout().ScrollOf(scrollID); !ok || geometry.Offset <= 0 {
						t.Fatalf("highlight did not auto-scroll the source: %+v", geometry)
					}
					assertContextPreviewTone(t, p, frame, term, "search.current")
				})
			}
		})
	}
}

func TestContextSourcePreviewSettingsAndManualScroll(t *testing.T) {
	_, p := openPrototypeStore(t)
	const term = "settings-anchor"
	item := mustCreate(t, p.Records(), "context", values.Map{"title": "Settings reference", "value": term, "notes": "Local fallback note"})
	turn := mustCreate(t, p.Records(), "turn", values.Map{"title": "Settings turn", "response": contextPreviewResponse("Settings", term)})
	relateContextPreview(t, item, turn)

	// The first real motion starts at the renderer's highlight-driven offset.
	screen, _ := selectContextPreview(t, p, openContextIndex(t, p), item.Ref())
	for range 2 {
		screen, _ = contextPreviewStep(t, p, screen, values.KeyEvent{Key: "tab"})
	}
	_, focused := screen.Top().Page().FocusedLeaf()
	if focused.Kind() != values.RegionMarkdown {
		t.Fatalf("tab did not focus the source Markdown: %s", screen.FormatSummary())
	}
	scrollID, _ := contextPreviewMarkdown(t, p, screen, "noun.detail", item.Ref())
	for _, motion := range []struct {
		key   string
		delta int
	}{{"j", 1}, {"k", -1}} {
		before, ok := screen.Layout().ScrollOf(scrollID)
		if !ok || before.Offset < 2 || before.Offset >= before.MaxOffset {
			t.Fatalf("fixture needs room to scroll in both directions: %+v", before)
		}
		moved, frame := contextPreviewStep(t, p, screen, values.KeyEvent{Key: motion.key, Text: motion.key})
		want := before.Offset + motion.delta
		if after, ok := frame.Layout().ScrollOf(scrollID); !ok || after.Offset != want {
			t.Errorf("first %s offset = %d, want %d from highlight offset %d", motion.key, after.Offset, want, before.Offset)
		}
		_, frame = contextPreviewStep(t, p, moved, values.LayoutEvent{})
		if after, ok := frame.Layout().ScrollOf(scrollID); !ok || after.Offset != want {
			t.Errorf("layout reset manual %s offset to %d, want %d", motion.key, after.Offset, want)
		}
	}

	sourceSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "context.sourcePreview"})
	mustSet(t, sourceSetting, "value", false)
	screen, _ = selectContextPreview(t, p, openContextIndex(t, p), item.Ref())
	_, props := contextPreviewMarkdown(t, p, screen, "noun.detail", item.Ref())
	content := props.String("markdown", "")
	if !strings.Contains(content, "Local fallback note") || strings.Contains(content, "Settings opening") {
		t.Fatalf("source opt-out did not restore local content: %q", content)
	}
	mustSet(t, sourceSetting, "value", true)

	highlightSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "context.highlightValue"})
	mustSet(t, highlightSetting, "value", false)
	screen, frame := selectContextPreview(t, p, openContextIndex(t, p), item.Ref())
	scrollID, props = contextPreviewMarkdown(t, p, screen, "noun.detail", item.Ref())
	if term := props.String("highlight", ""); term != "" {
		t.Errorf("highlight opt-out kept %q", term)
	}
	if geometry, ok := frame.Layout().ScrollOf(scrollID); !ok || geometry.Offset != 0 {
		t.Errorf("highlight opt-out left viewport at %+v", geometry)
	}
	mustSet(t, highlightSetting, "value", true)

	toneSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "context.highlightTone"})
	mustSet(t, toneSetting, "value", "badge.warning")
	_, frame = selectContextPreview(t, p, openContextIndex(t, p), item.Ref())
	assertContextPreviewTone(t, p, frame, term, "badge.warning")
}

func TestContextPreviewLegacyInlineTable(t *testing.T) {
	_, p := openPrototypeStore(t)
	const table = "| Operator | Meaning |\n| --- | --- |\n| `===` / `!==` | Compare |\n| `present` | `a !== b` |"
	item := mustCreate(t, p.Records(), "context", values.Map{"title": "!==", "value": "!==", "contextKind": "code"})
	page := mustCreate(t, p.Records(), "ui.page", values.Map{"title": "Operators", "root": values.Map{"kind": "markdown", "props": values.Map{"markdown": "Earlier `a !== b`\n\n### Table\n" + table + "\n\nLater prose"}}})
	mustCreate(t, p.Records(), "context.occurrence", values.Map{"title": "!==", "context": item.Ref(), "of": page.Ref(), "source": "response", "at": "2026-12-03T07:26:10Z"})
	screen, _ := selectContextPreview(t, p, openContextIndex(t, p), item.Ref())
	_, props := contextPreviewMarkdown(t, p, screen, "noun.detail", item.Ref())
	if got := props.String("markdown", ""); !strings.Contains(got, table) || strings.Contains(got, "Earlier") || strings.Contains(got, "Later prose") {
		t.Fatalf("want enclosing table, got %q", got)
	}
}
