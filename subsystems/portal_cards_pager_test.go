package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPortalAndPaneHomeDropContextGroup(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{
		filepath.Join("ui", "pages", "portal.json"),
		filepath.Join("ui", "pages", "pane-home.json"),
	} {
		raw, err := os.ReadFile(rel)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(raw)
		if strings.Contains(text, "Links / Context") || strings.Contains(text, `"label": "Context"`) {
			t.Fatalf("%s still references Links / Context or context:\n%s", rel, text)
		}
	}

	_, proto := openPrototypeStore(t)
	active := seedPortalPane(t, proto, "alpha")
	createPortalRecord(t, proto, "turn", values.Map{"title": "Turn 1", "pane": active.pane.Ref()})
	h := mountPortalV2(t, proto)

	for _, group := range h.region("nav").Nav().Groups() {
		if group.Label == "Links / Context" {
			t.Fatalf("portal nav still contains Links / Context group: %+v", group)
		}
	}
	if strings.Contains(h.frame.String(), "LINKS / CONTEXT") || strings.Contains(h.frame.String(), "Links / Context") {
		t.Fatalf("portal frame still renders Links / Context:\n%s", h.frame.String())
	}
}

func TestTurnCardsZeroBadgeOptOutSetting(t *testing.T) {
	t.Parallel()
	configDir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, configDir)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "alpha shell", "runStatus": "running"})
	doc := createPortalRecord(t, proto, "document", values.Map{"title": "Doc 1", "body": "doc body"})
	turn := createPortalRecord(t, proto, "turn", values.Map{
		"title":      "Check zero badges",
		"pane":       pane.Ref(),
		"prompt":     "Verify badge filtering",
		"turnStatus": "done",
	})
	if _, err := turn.Relate("artifact", doc.Ref()); err != nil {
		t.Fatal(err)
	}

	h := mountPortalV2(t, proto)
	out := h.frame.String()
	if !strings.Contains(out, "Docs 1") {
		t.Fatalf("expected non-zero Docs 1 badge on Turn card:\n%s", out)
	}
	for _, hidden := range []string{"Pages 0", "Decisions 0", "Q&A 0", "Lanes 0"} {
		if strings.Contains(out, hidden) {
			t.Fatalf("expected zero badge %q to be hidden by default:\n%s", hidden, out)
		}
	}

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "cards.showZeroBadges"})
	mustSet(t, setting, "value", true)
	h.step(values.LayoutEvent{})
	out = h.frame.String()
	for _, shown := range []string{"Docs 1", "Subpanes 1", "Pages 0", "Decisions 0", "Q&A 0", "Lanes 0"} {
		if !strings.Contains(out, shown) {
			t.Fatalf("expected %q when cards.showZeroBadges=true:\n%s", shown, out)
		}
	}
}

func TestFocusedTurnCardNoFocusBgAndReadableBadgeFields(t *testing.T) {
	t.Parallel()
	configDir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, configDir)
	// The workbench panel wash shares the raised surface with focus.bg, so
	// the card tint is measured on the flat classic chrome.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "ui.style"}), "value", "classic")
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "alpha shell", "runStatus": "running"})
	createPortalRecord(t, proto, "turn", values.Map{
		"title":      "Readable turn card",
		"pane":       pane.Ref(),
		"prompt":     "Inspect the lag",
		"summary":    "Removed context group",
		"turnStatus": "done",
	})

	h := mountPortalV2(t, proto)
	h.key("tab")

	tree := proto.UI().Project(h.screen)
	nodes := tree.Nodes()
	focusedIdx := -1
	for i, node := range nodes {
		if node.Kind == "card" && node.ID == tree.FocusID() {
			focusedIdx = i
			break
		}
	}
	if focusedIdx < 0 {
		t.Fatalf("expected focused KindCard, focusID=%q", tree.FocusID())
	}
	focusedCard := nodes[focusedIdx]
	if len(focusedCard.Children) != 3 {
		t.Fatalf("expected 3 field rows inside focused Turn card, got %d", len(focusedCard.Children))
	}
	wantFields := []struct {
		label string
		value string
	}{
		{label: "[ Prompt ]", value: "Inspect the lag"},
		{label: "[ Summary ]", value: "Removed context group"},
		{label: "[ Turn Status ]", value: "done"},
	}
	for i, want := range wantFields {
		row := focusedCard.Children[i]
		if row.Kind != "hstack" || len(row.Children) != 2 {
			t.Fatalf("field row %d = %+v, want hstack with 2 children", i, row)
		}
		labelNode, valueNode := row.Children[0], row.Children[1]
		if labelNode.Props["text"] != want.label || labelNode.Tone != "accent" {
			t.Fatalf("labelNode %d = text=%v tone=%q, want %q / accent", i, labelNode.Props["text"], labelNode.Tone, want.label)
		}
		if valueNode.Props["text"] != want.value || valueNode.Tone != "" {
			t.Fatalf("valueNode %d = text=%v tone=%q, want %q / default empty tone", i, valueNode.Props["text"], valueNode.Tone, want.value)
		}
	}

	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 40}}
	termFrame, err := proto.Rendering().Paint(tree, target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(termFrame.String())
	for _, want := range []string{"[ Prompt ]", "Inspect the lag", "[ Summary ]", "Removed context group", "[ Turn Status ]", "done"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rendered Turn card missing %q:\n%s", want, plain)
		}
	}

	theme := proto.Rendering().Resolve(target.Theme)
	focusBgSGR := sgrRGB(t, "48", theme.Tone("focus.bg").Bg)
	focusBorderSGR := sgrRGB(t, "38", theme.Tone("focus.border").Fg)
	rect, ok := termFrame.Layout().RectOf(focusedCard.ID)
	if !ok {
		t.Fatalf("missing layout rect for focused card %q", focusedCard.ID)
	}
	lines := termFrame.Lines()
	var sawBorder, sawTitleBg, sawValueBg bool
	for y := rect.Y; y < rect.Y+rect.H && y < len(lines); y++ {
		if strings.Contains(lines[y], focusBorderSGR) {
			sawBorder = true
		}
		plainLine := rendering.StripEscapes(lines[y])
		if strings.Contains(plainLine, "Readable turn card") && strings.Contains(lines[y], focusBgSGR) {
			sawTitleBg = true
		}
		if idx := strings.Index(lines[y], "Inspect the lag"); idx >= 0 && strings.Contains(lines[y][idx:], focusBgSGR) {
			sawValueBg = true
		}
	}
	if !sawBorder {
		t.Fatalf("focused card lost focus.border (%s)", focusBorderSGR)
	}
	if sawTitleBg || sawValueBg {
		t.Fatalf("focused card unexpectedly painted focus.bg (%s) when cards.focusBg=false (titleBg=%v valueBg=%v)", focusBgSGR, sawTitleBg, sawValueBg)
	}

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "cards.focusBg"})
	mustSet(t, setting, "value", true)
	withBgFrame, err := proto.Rendering().Paint(tree, target)
	if err != nil {
		t.Fatal(err)
	}
	withBgLines := withBgFrame.Lines()
	var sawOptInBg bool
	for y := rect.Y + 1; y < rect.Y+rect.H-1 && y < len(withBgLines); y++ {
		if strings.Contains(rendering.StripEscapes(withBgLines[y]), "Readable turn card") && strings.Contains(withBgLines[y], focusBgSGR) {
			sawOptInBg = true
			break
		}
	}
	if !sawOptInBg {
		t.Fatalf("focused card did not paint focus.bg (%s) when cards.focusBg=true", focusBgSGR)
	}
}

func TestPortalNavPerSectionPager(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	project := createPortalRecord(t, proto, "task", values.Map{"title": "pager project"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": "pager task", "parent": project.Ref()})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "pager shell", "task": task.Ref(), "runStatus": "running"})

	var turns []values.Record
	for i := range 7 {
		turns = append(turns, createPortalRecord(t, proto, "turn", values.Map{
			"title":     fmt.Sprintf("Turn %d", i+1),
			"pane":      pane.Ref(),
			"createdAt": fmt.Sprintf("2026-12-07T08:00:%02dZ", i),
		}))
	}
	var docs []values.Record
	for i := range 4 {
		docs = append(docs, createPortalRecord(t, proto, "document", values.Map{
			"title":     fmt.Sprintf("Doc %d", i+1),
			"task":      project.Ref(),
			"pane":      pane.Ref(),
			"body":      fmt.Sprintf("doc body %d", i+1),
			"createdAt": fmt.Sprintf("2026-12-07T07:00:%02dZ", i),
		}))
	}

	h := mountPortalV2(t, proto)
	h.wantDepth(3)
	h.wantGroup("Turns", turns[6].Ref(), turns[5].Ref(), turns[4].Ref())
	h.wantGroup("Docs", docs[3].Ref(), docs[2].Ref(), docs[1].Ref())
	if !strings.Contains(h.frame.String(), "TURNS (1–3 of 7 · p1/3)") {
		t.Fatalf("missing page 1 Turns heading:\n%s", h.frame.String())
	}
	if !strings.Contains(h.frame.String(), "DOCS (1–3 of 4 · p1/2)") {
		t.Fatalf("missing page 1 Docs heading:\n%s", h.frame.String())
	}

	selectSectionControl := func(section, title string) {
		t.Helper()
		h.selectNav(section+"/"+title, func(rec values.Record) bool {
			isPager, _ := rec.Field("sectionPager").AsBool()
			return isPager && rec.Field("section").DisplayText() == section && rec.Title() == title
		})
	}
	hasSectionControl := func(section, title string) bool {
		return slices.ContainsFunc(h.region("nav").Nav().VisibleItems().Items(), func(rec values.Record) bool {
			isPager, _ := rec.Field("sectionPager").AsBool()
			return isPager && rec.Field("section").DisplayText() == section && rec.Title() == title
		})
	}

	if hasSectionControl("Turns", "‹ Prev") || !hasSectionControl("Turns", "Next ›") {
		t.Fatalf("expected only Next › on Turns page 1")
	}

	// Page 1 -> Page 2 for Turns leaves Docs untouched on Page 1.
	selectSectionControl("Turns", "Next ›")
	h.key("enter")
	h.wantGroup("Turns", turns[3].Ref(), turns[2].Ref(), turns[1].Ref())
	h.wantGroup("Docs", docs[3].Ref(), docs[2].Ref(), docs[1].Ref())
	if !strings.Contains(h.frame.String(), "TURNS (4–6 of 7 · p2/3)") {
		t.Fatalf("missing page 2 Turns heading:\n%s", h.frame.String())
	}
	if !hasSectionControl("Turns", "‹ Prev") || !hasSectionControl("Turns", "Next ›") {
		t.Fatalf("expected both ‹ Prev and Next › on Turns page 2")
	}

	// Page 2 -> Page 3 (last page) keeps cursor inside Turns on ‹ Prev.
	h.key("enter")
	h.wantGroup("Turns", turns[0].Ref())
	h.wantGroup("Docs", docs[3].Ref(), docs[2].Ref(), docs[1].Ref())
	if !strings.Contains(h.frame.String(), "TURNS (7–7 of 7 · p3/3)") {
		t.Fatalf("missing page 3 Turns heading:\n%s", h.frame.String())
	}
	if !hasSectionControl("Turns", "‹ Prev") || hasSectionControl("Turns", "Next ›") {
		t.Fatalf("expected only ‹ Prev on Turns page 3")
	}

	// Page 3 -> Page 2 -> Page 1 via ‹ Prev.
	h.key("enter")
	h.wantGroup("Turns", turns[3].Ref(), turns[2].Ref(), turns[1].Ref())
	selectSectionControl("Turns", "‹ Prev")
	h.key("enter")
	h.wantGroup("Turns", turns[6].Ref(), turns[5].Ref(), turns[4].Ref())
	if !strings.Contains(h.frame.String(), "TURNS (1–3 of 7 · p1/3)") {
		t.Fatalf("did not return to page 1 Turns heading:\n%s", h.frame.String())
	}

	// Advancing to page 2, then changing depth resets section pagination cleanly.
	selectSectionControl("Turns", "Next ›")
	h.key("enter")
	h.wantGroup("Turns", turns[3].Ref(), turns[2].Ref(), turns[1].Ref())
	h.selectNavTitle("Nav depth")
	h.key("2")
	h.wantDepth(2)
	h.wantGroup("Turns", turns[6].Ref(), turns[5].Ref())
	if !strings.Contains(h.frame.String(), "TURNS (1–2 of 7 · p1/4)") {
		t.Fatalf("depth change did not reset Turns pagination:\n%s", h.frame.String())
	}

	// Advancing to page 3, then filtering to a narrower set clamps the page cleanly.
	selectSectionControl("Turns", "Next ›")
	h.keys("enter", "enter")
	h.wantGroup("Turns", turns[2].Ref(), turns[1].Ref())
	h.keys("g", "f", "/")
	h.step(values.KeyEvent{Key: "paste", Text: "title"})
	h.keys("ctrl+n", "space", "ctrl+n", "l", "l", "space")
	h.step(values.KeyEvent{Key: "paste", Text: "Turn 7"})
	h.keys("enter", "enter")
	h.wantGroup("Turns", turns[6].Ref())
	if !strings.Contains(h.frame.String(), "TURNS (showing 1 of 1)") {
		t.Fatalf("filter did not clamp Turns section cleanly:\n%s", h.frame.String())
	}
}

func sgrRGB(t *testing.T, channel, rgb string) string {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(rgb, "#"), 16, 24)
	if err != nil {
		t.Fatalf("invalid theme RGB %q: %v", rgb, err)
	}
	return fmt.Sprintf("%s;2;%d;%d;%d", channel, n>>16, n>>8&255, n&255)
}
