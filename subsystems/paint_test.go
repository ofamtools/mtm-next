package subsystems_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func paintRegionOf(t *testing.T, screen values.Screen) values.Region {
	t.Helper()
	_, r := screen.Top().Page().FocusedLeaf()
	if r.ViewKey() != "paint" {
		t.Fatalf("focused region viewKey = %q, want paint (%s)", r.ViewKey(), screen.FormatSummary())
	}
	return r
}

func paintStepText(t *testing.T, proto *subsystems.Prototype, screen values.Screen, ev values.InputEvent, width, height int) (values.Screen, string, string) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: width, Height: height}}
	next, frame, _, err := proto.Step(screen, ev, target)
	if err != nil {
		t.Fatalf("Step(%T): %v", ev, err)
	}
	textFrame, err := proto.Rendering().Paint(proto.UI().Project(next), values.RenderTarget{
		Surface: values.SurfaceText,
		Size:    values.Size{Width: width, Height: height},
	})
	if err != nil {
		t.Fatalf("Paint(text): %v", err)
	}
	return next, frame.String(), textFrame.String()
}

func callPaintMCP(t *testing.T, server *httptest.Server, tool string, args values.Map) values.Map {
	t.Helper()
	body, err := json.Marshal(values.Map{
		"jsonrpc": "2.0",
		"id":      "paint-agent",
		"method":  "tools/call",
		"params":  values.Map{"name": tool, "arguments": args},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Post(server.URL+"/mcp", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("MCP HTTP status %s", resp.Status)
	}
	var rpcResp struct {
		Result struct {
			Structured values.Map `json:"structuredContent"`
			IsError    bool       `json:"isError"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		t.Fatal(err)
	}
	if rpcResp.Error != nil {
		t.Fatalf("MCP %s RPC error: %+v", tool, rpcResp.Error)
	}
	if rpcResp.Result.IsError {
		t.Fatalf("MCP %s tool error: %+v", tool, rpcResp.Result.Content)
	}
	return rpcResp.Result.Structured
}

func TestPaintCanvasInteractiveToolsAndPersistence(t *testing.T) {
	store, proto := openPrototypeStore(t)

	// Open standalone via g p Page Picker -> invokes paint.open -> creates paint record.
	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "paint")
	route := screen.ActiveRoute()
	if route.View != "paint" || route.Ref == nil || route.Ref.Kind != "paint" {
		t.Fatalf("Page Picker did not open paint canvas: route=%+v", route)
	}
	canvasRef := *route.Ref

	// Move cursor with h/j/k/l, arrows, and H/J/K/L (step 5).
	screen = listKeys(t, proto, screen, "L", "J", "l", "j", "left", "up")
	st := paintRegionOf(t, screen).PaintState()
	if st.CursorX != 5 || st.CursorY != 5 {
		t.Fatalf("cursor = (%d,%d), want (5,5)", st.CursorX, st.CursorY)
	}

	// Cycle colors & brush, stamp, erase, undo.
	screen = listKeys(t, proto, screen, "n", "N", "]", "space")
	st = paintRegionOf(t, screen).PaintState()
	rec, err := proto.Records().Load(canvasRef)
	if err != nil {
		t.Fatal(err)
	}
	c := values.PaintCanvasFromRecord(rec)
	cell, ok := c.Cell(5, 5)
	if !ok || cell.Ch != st.Brush() || cell.Fg != st.Fg() || cell.Bg != st.Bg() {
		t.Fatalf("stamped cell = %+v (ok=%v), want brush=%q fg=%q bg=%q", cell, ok, st.Brush(), st.Fg(), st.Bg())
	}

	// Eyedropper picks exact style from (5,5) after resetting colors & brush.
	screen = listKeys(t, proto, screen, "0", "[", "y")
	st = paintRegionOf(t, screen).PaintState()
	if st.Brush() != cell.Ch || st.Fg() != cell.Fg || st.Bg() != cell.Bg {
		t.Fatalf("eyedropper = brush:%q fg:%q bg:%q, want %+v", st.Brush(), st.Fg(), st.Bg(), cell)
	}

	// Continuous draw mode (d + movement draws stroke).
	screen = listKeys(t, proto, screen, "d", "l", "l", "d")
	rec, _ = proto.Records().Load(canvasRef)
	c = values.PaintCanvasFromRecord(rec)
	for x := 5; x <= 7; x++ {
		if _, has := c.Cell(x, 5); !has {
			t.Fatalf("draw mode missed (%d,5)", x)
		}
	}

	// Erase cell (x) and Undo (u) restores it.
	screen = listKeys(t, proto, screen, "x")
	rec, _ = proto.Records().Load(canvasRef)
	if _, has := values.PaintCanvasFromRecord(rec).Cell(7, 5); has {
		t.Fatal("x did not erase (7,5)")
	}
	screen = listKeys(t, proto, screen, "u")
	rec, _ = proto.Records().Load(canvasRef)
	if _, has := values.PaintCanvasFromRecord(rec).Cell(7, 5); !has {
		t.Fatal("u did not undo erase at (7,5)")
	}

	// Inline text mode: enter with i, type letters including g/q/space, Enter newline, Backspace, Esc exit.
	screen = listKeys(t, proto, screen, "H", "K", "j", "l", "i")
	if got := paintRegionOf(t, screen).LocalMode(); got != values.PaintTextMode {
		t.Fatalf("mode after i = %q, want %q", got, values.PaintTextMode)
	}
	for _, k := range []string{"g", "q", " ", "1", "enter", "O", "K", "Z", "backspace", "esc"} {
		ev := values.KeyEvent{Key: k, Text: k}
		if k == " " {
			ev = values.KeyEvent{Key: "space", Text: " "}
		} else if k == "enter" || k == "backspace" || k == "esc" {
			ev = values.KeyEvent{Key: k}
		}
		screen, _, _ = paintStepText(t, proto, screen, ev, 100, 34)
	}
	if got := paintRegionOf(t, screen).LocalMode(); got != values.PaintMode {
		t.Fatalf("mode after esc = %q, want %q", got, values.PaintMode)
	}
	rec, _ = proto.Records().Load(canvasRef)
	ascii := values.PaintCanvasFromRecord(rec).SnapshotASCII()
	if !strings.Contains(ascii, "gq 1") || !strings.Contains(ascii, "OK") || strings.Contains(ascii, "OKZ") {
		t.Fatalf("text mode ASCII mismatch:\n%s", ascii)
	}

	// Two-point interactive Box (B cycles border, b sets anchor, move, b commits) + FloodFill (f) + Line (v).
	screen = listKeys(t, proto, screen, "X") // Clear canvas cleanly first
	rec, _ = proto.Records().Load(canvasRef)
	if got := values.PaintCanvasFromRecord(rec).CellCount(); got != 0 {
		t.Fatalf("X did not clear canvas: %d cells remain", got)
	}
	screen = listKeys(t, proto, screen, "B", "b", "L", "J", "b")
	// Move inside box and flood fill, then draw a line outside.
	screen = listKeys(t, proto, screen, "h", "k", "f", "L", "v", "L", "v")
	rec, _ = proto.Records().Load(canvasRef)
	c = values.PaintCanvasFromRecord(rec)
	if c.CellCount() < 30 {
		t.Fatalf("expected box + flood fill + line to populate >= 30 cells, got %d", c.CellCount())
	}

	// Render ANSI + Text frames and verify truecolor escapes + toolbar + grid dots.
	_, ansiFrame, textFrame := paintStepText(t, proto, screen, values.LayoutEvent{}, 120, 36)
	if !strings.Contains(ansiFrame, "\x1b[38;2;") || !strings.Contains(ansiFrame, "\x1b[48;2;") {
		t.Fatal("rendered ANSI frame missing 24-bit truecolor escape sequences")
	}
	if !strings.Contains(textFrame, "PAINT") || !strings.Contains(textFrame, "·") {
		t.Fatalf("rendered text frame missing toolbar or grid dots:\n%s", textFrame)
	}

	// Opt-out setting paint.showGrid = false hides alignment dots in the canvas body.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "paint.showGrid"}), "value", false)
	_, _, noGridText := paintStepText(t, proto, screen, values.LayoutEvent{}, 120, 36)
	bodyLines := strings.Split(noGridText, "\n")
	if len(bodyLines) > 5 && strings.Contains(strings.Join(bodyLines[5:], "\n"), "·") {
		t.Fatalf("paint.showGrid=false still rendered grid dots in canvas body:\n%s", noGridText)
	}

	// Complete transparency: pressing S opens Show with every paint property visible.
	showScreen := listKeys(t, proto, screen, "S")
	if showScreen.ActiveRoute().View != "show" {
		t.Fatalf("S did not open Show view: %+v", showScreen.ActiveRoute())
	}

	// Persistence across a fresh Prototype over the same SQLite DB.
	reopened, err := data.Open(store.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	fresh := subsystems.NewPrototype(reopened, nil)
	persisted, err := fresh.Records().Load(canvasRef)
	if err != nil {
		t.Fatal(err)
	}
	if got := values.PaintCanvasFromRecord(persisted).CellCount(); got != c.CellCount() {
		t.Fatalf("persisted cellCount = %d, want %d", got, c.CellCount())
	}
}

func TestPaintCanvasLiveHumanAgentCoEditing(t *testing.T) {
	_, proto := openPrototypeStore(t)
	server := httptest.NewServer(proto.Serving().Handler())
	t.Cleanup(server.Close)

	// Verify MCP tools/list exposes paint.* verbs automatically (zero special cases).
	listBody, _ := json.Marshal(values.Map{"jsonrpc": "2.0", "id": "list", "method": "tools/list"})
	resp, err := server.Client().Post(server.URL+"/mcp", "application/json", bytes.NewReader(listBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var listRes struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listRes); err != nil {
		t.Fatal(err)
	}
	toolNames := map[string]bool{}
	for _, item := range listRes.Result.Tools {
		toolNames[item.Name] = true
	}
	for _, want := range []string{"paint.open", "paint.box", "paint.text", "paint.line", "paint.fill", "paint.cells", "paint.snapshot"} {
		if !toolNames[want] {
			t.Errorf("MCP tools/list missing %q", want)
		}
	}

	// 1. Human opens canvas in TUI, draws a box at (1,1)-(13,5) and types "HUMAN" inside.
	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "paint")
	canvasRef := *screen.ActiveRoute().Ref
	screen = listKeys(t, proto, screen,
		"l", "j", // cursor at (1,1)
		"b",                // set box anchor at (1,1)
		"L", "L", "l", "l", // X = 13
		"j", "j", "j", "j", // Y = 5
		"b",                // draw human box (1,1)-(13,5)
		"H", "H", "k", "k", // cursor at (3,3)
		"i", "H", "U", "M", "A", "N", "esc",
	)
	humanCursor := paintRegionOf(t, screen).PaintState()

	// 2. Agent reads paint.snapshot via MCP and sees the human's box & label.
	snapRes := callPaintMCP(t, server, "paint.snapshot", values.Map{"ref": canvasRef.String()})
	snap, _ := snapRes["result"].(map[string]any)
	snapASCII, _ := snap["ascii"].(string)
	if !strings.Contains(snapASCII, "HUMAN") || !strings.Contains(snapASCII, "╭") {
		t.Fatalf("agent paint.snapshot missed human edits:\n%s", snapASCII)
	}

	// 3. Agent co-edits the exact same canvas via MCP: adds a titled box, colored label & batch cells.
	callPaintMCP(t, server, "paint.box", values.Map{
		"ref":   canvasRef.String(),
		"x":     18,
		"y":     1,
		"w":     18,
		"h":     5,
		"style": "double",
		"fg":    "#a6e3a1",
		"title": "Agent",
	})
	callPaintMCP(t, server, "paint.text", values.Map{
		"ref":  canvasRef.String(),
		"x":    20,
		"y":    3,
		"text": "CO-EDIT LIVE!",
		"fg":   "#f9e2af",
		"bg":   "#1e1e2e",
		"bold": true,
	})
	callPaintMCP(t, server, "paint.cells", values.Map{
		"ref": canvasRef.String(),
		"cells": []values.Map{
			{"x": 15, "y": 3, "ch": "─", "fg": "#bb9af7"},
			{"x": 16, "y": 3, "ch": "▶", "fg": "#bb9af7"},
		},
	})

	// 4. Human's live TUI page refreshes automatically on LayoutEvent and renders BOTH edits!
	screen, ansiFrame, textFrame := paintStepText(t, proto, screen, values.LayoutEvent{}, 120, 34)
	for _, want := range []string{"HUMAN", "╔ Agent", "CO-EDIT LIVE!", "─▶"} {
		if !strings.Contains(textFrame, want) {
			t.Errorf("live TUI frame missing %q after agent co-edit:\n%s", want, textFrame)
		}
	}
	// Agent's truecolor mint (#a6e3a1 = 166;227;161) and amber (#f9e2af = 249;226;175) appear in ANSI output.
	if !strings.Contains(ansiFrame, "38;2;166;227;161") || !strings.Contains(ansiFrame, "38;2;249;226;175") {
		t.Fatal("live TUI ANSI frame missing agent truecolor cells")
	}
	// Human's local cursor state was preserved across the live SQLite reload.
	afterCursor := paintRegionOf(t, screen).PaintState()
	if afterCursor.CursorX != humanCursor.CursorX || afterCursor.CursorY != humanCursor.CursorY {
		t.Fatalf("live refresh lost human cursor: got (%d,%d), want (%d,%d)",
			afterCursor.CursorX, afterCursor.CursorY, humanCursor.CursorX, humanCursor.CursorY)
	}

	// 5. Human stamps one more cell — must NOT clobber the agent's cells!
	screen = listKeys(t, proto, screen, "j", "j", "space")
	finalSnap := callPaintMCP(t, server, "paint.snapshot", values.Map{"ref": canvasRef.String()})
	finalASCII, _ := finalSnap["result"].(map[string]any)["ascii"].(string)
	if !strings.Contains(finalASCII, "HUMAN") || !strings.Contains(finalASCII, "CO-EDIT LIVE!") {
		t.Fatalf("subsequent human edit clobbered collaborative canvas:\n%s", finalASCII)
	}
}

func TestPaint2DPalettePickerAndColorSwap(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := commandCollection(t, proto, mountPickerOrigin(t, proto), "paint.open", values.Args{"title": "Palette Test"})

	// Open 2D FG palette via 'p', navigate 2D with live preview, switch to BG with Tab, commit with Enter.
	screen = listKeys(t, proto, screen, "p")
	reg := paintRegionOf(t, screen)
	if reg.LocalMode() != values.PaintPaletteMode || !reg.PaintState().PaletteOpen || reg.PaintState().PaletteTarget != "fg" {
		t.Fatalf("expected open FG palette, got mode=%q state=%+v", reg.LocalMode(), reg.PaintState())
	}
	// Render check: palette drawer renders Neutrals, Pastel..Dark and hue columns.
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 110, Height: 30}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Neutrals", "Pastel", "Vivid", "Red", "Sky", "Preview:"} {
		if !strings.Contains(frame.String(), want) {
			t.Fatalf("palette drawer missing %q:\n%s", want, frame.String())
		}
	}

	// Move right & down -> live previews FG; Tab switches to BG; move to Neutrals Black; Enter commits.
	screen = listKeys(t, proto, screen, "l", "j")
	pickedFg := paintRegionOf(t, screen).PaintState().Fg()
	if pickedFg == "" {
		t.Fatalf("moving in palette did not live-preview FG")
	}
	screen = listKeys(t, proto, screen, "tab", "j", "l", "enter")
	st := paintRegionOf(t, screen).PaintState()
	if st.PaletteOpen || paintRegionOf(t, screen).LocalMode() != values.PaintMode {
		t.Fatalf("Enter did not close palette: open=%v mode=%q", st.PaletteOpen, paintRegionOf(t, screen).LocalMode())
	}
	pickedBg := st.Bg()
	if st.Fg() != pickedFg || pickedBg == "" {
		t.Fatalf("committed colors fg=%q bg=%q, want fg=%q non-empty bg", st.Fg(), pickedBg, pickedFg)
	}

	// Instant 's' swaps FG <-> BG.
	screen = listKeys(t, proto, screen, "s")
	swapped := paintRegionOf(t, screen).PaintState()
	if swapped.Fg() != pickedBg || swapped.Bg() != pickedFg {
		t.Fatalf("s did not swap FG/BG: got (%q,%q), want (%q,%q)", swapped.Fg(), swapped.Bg(), pickedBg, pickedFg)
	}

	// Open palette via 'C' (BG), preview a change, then Esc restores previous colors.
	screen = listKeys(t, proto, screen, "C", "j", "l", "esc")
	restored := paintRegionOf(t, screen).PaintState()
	if restored.PaletteOpen || restored.Fg() != swapped.Fg() || restored.Bg() != swapped.Bg() {
		t.Fatalf("Esc did not restore colors: got (%q,%q) open=%v, want (%q,%q)",
			restored.Fg(), restored.Bg(), restored.PaletteOpen, swapped.Fg(), swapped.Bg())
	}
}
