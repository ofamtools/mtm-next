package subsystems_test

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

// seedRichOutline makes two roots, each with two second-level tasks; the
// first of them holds a third- and a fourth-level task.
func seedRichOutline(t *testing.T, proto *subsystems.Prototype) {
	t.Helper()
	add := func(title string, parent values.Record, fields values.Map) values.Record {
		row := values.Map{"title": title}
		for k, v := range fields {
			row[k] = v
		}
		if !parent.Ref().IsZero() {
			row["parent"] = parent.Ref().String()
		}
		return mustCreate(t, proto.Records(), "task", row)
	}
	var none values.Record
	ship := add("Ship rich outline", none, values.Map{"workStatus": "active"})
	design := add("Design cards", ship, nil)
	pick := add("Pick tokens", design, values.Map{"workStatus": "blocked"})
	add("Check contrast", pick, nil)
	add("Write tests", ship, values.Map{"workStatus": "done"})
	release := add("Release", none, values.Map{"workStatus": "done"})
	add("Tag build", release, nil)
	add("Bump consumers", release, nil)
}

func openOutlineView(t *testing.T, proto *subsystems.Prototype, view string) (values.Screen, string) {
	t.Helper()
	if view != "" {
		mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "outline.view"}), "value", view)
	}
	screen := openInlineOutline(t, proto, proto.TasksRoute())
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 80, Height: 60}})
	if err != nil {
		t.Fatal(err)
	}
	return screen, rendering.StripEscapes(frame.String())
}

func lineIndex(lines []string, text string) int {
	for i, line := range lines {
		if strings.Contains(line, text) {
			return i
		}
	}
	return -1
}

func isRule(line string) bool {
	return strings.Count(line, "─") > 20 && strings.Trim(line, "─┃│ ") == ""
}

func TestRichOutlineView(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedRichOutline(t, proto)
	screen, text := openOutlineView(t, proto, "rich")
	lines := strings.Split(text, "\n")
	// The page header repeats the selected root's title; start at the view's
	// first rule.
	for len(lines) > 0 && !isRule(lines[0]) {
		lines = lines[1:]
	}

	// Level 1 is a heading between two rules, done or not.
	for _, root := range []string{"Ship rich outline ● active", "Release ✓ done"} {
		i := lineIndex(lines, root)
		if i < 1 || i+1 >= len(lines) || !isRule(lines[i-1]) || !isRule(lines[i+1]) {
			t.Fatalf("root %q is not between rules:\n%s", root, text)
		}
	}
	// Level 2 cards: exactly one blank line between two cards.
	design, write := lineIndex(lines, "Design cards"), lineIndex(lines, "Write tests")
	if design < 0 || write < 0 || !strings.Contains(lines[write-1], "╭") ||
		!strings.Contains(lines[write-3], "╰") || strings.TrimSpace(strings.Trim(lines[write-2], "┃│")) != "" {
		t.Fatalf("level-2 cards are not one blank line apart:\n%s", text)
	}
	// Level 3+ sit inside the card, one indent step per level.
	col := func(title string) int { return strings.Index(lines[lineIndex(lines, title)], title) }
	if step := col("Pick tokens") - col("Design cards"); step <= 0 || col("Check contrast")-col("Pick tokens") != step {
		t.Fatalf("indent is not one step per level:\n%s", text)
	}
	if pick, card := lineIndex(lines, "Pick tokens"), lineIndex(lines, "Check contrast"); !strings.HasPrefix(strings.TrimLeft(lines[pick], "┃ "), "│") || !strings.HasPrefix(strings.TrimLeft(lines[card], "┃ "), "│") {
		t.Fatalf("deeper rows are not inside their card:\n%s", text)
	}

	// Layers: each level its own base tone; state merges over the title; the
	// status label keeps its status tone.
	type run struct{ Text, Tone string }
	type row struct {
		tone string
		runs []run
	}
	rows := map[string]row{}
	for _, n := range proto.UI().Project(screen).Nodes() {
		raw, err := json.Marshal(n.Props["runs"])
		var runs []run
		if err != nil || json.Unmarshal(raw, &runs) != nil || n.Ref == nil || len(runs) == 0 {
			continue
		}
		for _, r := range runs {
			rows[r.Text] = row{tone: n.Tone, runs: runs}
		}
	}
	runTone := func(title, text string) string {
		for _, r := range rows[title].runs {
			if r.Text == text {
				return r.Tone
			}
		}
		t.Fatalf("row %q has no run %q", title, text)
		return ""
	}
	tones := map[string]bool{}
	for _, title := range []string{"Ship rich outline", "Design cards", "Pick tokens", "Check contrast"} {
		tones[rows[title].tone] = true
	}
	if len(tones) != 4 || tones[""] {
		t.Fatalf("levels share a tone: %v", tones)
	}
	if rows["Release"].tone != "heading.1" || runTone("Release", "Release") != "md.done" {
		t.Fatalf("done root lost its heading or its done modifier: %q / %q", rows["Release"].tone, runTone("Release", "Release"))
	}
	if rows["Pick tokens"].tone != "outline.depth.3" || runTone("Pick tokens", "Pick tokens") != "" || runTone("Pick tokens", "blocked") != "status.blocked" {
		t.Fatalf("blocked level-3 row: tone %q, title %q, status %q", rows["Pick tokens"].tone, runTone("Pick tokens", "Pick tokens"), runTone("Pick tokens", "blocked"))
	}
}

func TestRichOutlineSettingDefaultKeepsTree(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedRichOutline(t, proto)
	screen, text := openOutlineView(t, proto, "")
	for _, n := range proto.UI().Project(screen).Nodes() {
		if strings.Contains(n.ID, "/rich") {
			t.Fatalf("default outline view drew rich node %s", n.ID)
		}
	}
	if !strings.Contains(text, "├─ ▾ Design cards") || strings.Contains(text, "╭") {
		t.Fatalf("default outline view is not the tree:\n%s", text)
	}
}

func TestRichOutlineInlineDraft(t *testing.T) {
	_, proto := openPrototypeStore(t)
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Original"})
	setOutlineEditPosition(t, proto, "in-place")
	screen, _ := openOutlineView(t, proto, "rich")
	screen = listKeys(t, proto, screen, "o")
	screen = prototypeKey(t, proto, screen, "paste", "Visible draft")
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 80, Height: 30}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendering.StripEscapes(frame.String()), "Visible draft") {
		t.Fatalf("missing rich draft: %s", frame.String())
	}
}
