package subsystems_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// modalSettings is a live settings layer over the built-in defaults.
type modalSettings map[string]any

func (m modalSettings) String(key, fallback string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return fallback
}

func (m modalSettings) Bool(key string, fallback bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return fallback
}

func (m modalSettings) Int(key string, fallback int) int {
	if v, ok := m[key].(int); ok {
		return v
	}
	return fallback
}

// modalHarness drives a prototype from the Live Panes page and keeps the
// frame of the last step.
type modalHarness struct {
	t      *testing.T
	proto  *subsystems.Prototype
	screen values.Screen
	frame  values.Frame
	size   values.Size
}

func mountModalHarness(t *testing.T, settings values.SettingsReader, size values.Size) *modalHarness {
	t.Helper()
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), settings)
	seedPrototypeGraph(t, proto)
	page, err := proto.UI().Open(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	h := &modalHarness{t: t, proto: proto, screen: proto.UI().Mount(page), size: size}
	h.step(values.LayoutEvent{})
	return h
}

func (h *modalHarness) step(ev values.InputEvent) {
	h.t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: h.size}
	next, frame, _, err := h.proto.Step(h.screen, ev, target)
	if err != nil {
		h.t.Fatalf("step %v: %v", ev, err)
	}
	h.screen, h.frame = next, frame
}

func (h *modalHarness) keys(keys ...string) {
	h.t.Helper()
	for _, key := range keys {
		h.step(values.KeyEvent{Key: key, Text: key})
	}
}

// overlay returns the solved outer rectangle of the top modal.
func (h *modalHarness) overlay() values.Rect {
	h.t.Helper()
	z := h.screen.Top().Z()
	if z == 0 {
		h.t.Fatalf("no modal is open: %s", h.screen.FormatSummary())
	}
	rect, ok := h.frame.Layout().RectOf(fmt.Sprintf("z%d", z))
	if !ok {
		h.t.Fatalf("frame has no rectangle for the modal at Z=%d", z)
	}
	return rect
}

func (h *modalHarness) window() values.Window {
	h.t.Helper()
	region, ok := h.screen.Top().Page().FocusedRegion()
	if !ok {
		h.t.Fatal("modal has no focused region")
	}
	return region.Nav().Window()
}

// listRect returns the solved rectangle of the focused modal list.
func (h *modalHarness) listRect() values.Rect {
	h.t.Helper()
	region, _ := h.screen.Top().Page().FocusedRegion()
	rect, ok := h.frame.Layout().RectOf(values.RegionViewID(h.screen.Top().Z(), region.ID()))
	if !ok {
		h.t.Fatalf("frame has no rectangle for list %s", region.ID())
	}
	return rect
}

var sgrRun = regexp.MustCompile("\x1b\\[([0-9;]*)m")

// cursorRow finds the highlighted row drawn inside rect: its screen line and
// text. Exactly one screen row carries the cursor highlight at its leading cell
// (rect.X); inline badge pills on unfocused rows only paint backgrounds mid-row.
func (h *modalHarness) cursorRow(rect values.Rect) (int, string) {
	h.t.Helper()
	line, text, found := -1, "", 0
	for y, raw := range strings.Split(h.frame.String(), "\n") {
		if y < rect.Y || y >= rect.Y+rect.H {
			continue
		}
		col, lit, rowLit := 0, false, false
		var highlighted []string
		last := 0
		emit := func(chunk string) {
			n := len([]rune(chunk))
			if lit && col <= rect.X && rect.X < col+n {
				rowLit = true
			}
			if lit && col >= rect.X && col < rect.X+rect.W && strings.TrimSpace(chunk) != "" {
				highlighted = append(highlighted, strings.TrimSpace(chunk))
			}
			col += n
		}
		for _, m := range sgrRun.FindAllStringSubmatchIndex(raw, -1) {
			emit(raw[last:m[0]])
			lit = strings.Contains(";"+raw[m[2]:m[3]]+";", ";48;")
			last = m[1]
		}
		emit(raw[last:])
		if rowLit && len(highlighted) > 0 {
			line, text = y, strings.Join(highlighted, " ")
			found++
		}
	}
	if found != 1 {
		h.t.Fatalf("modal list draws %d cursor rows, want exactly 1:\n%s", found, h.frame.String())
	}
	return line, text
}

func fixedShare(size values.Size, widthPct, heightPct int) values.Rect {
	w, hgt := size.Width*widthPct/100, size.Height*heightPct/100
	return values.Rect{X: (size.Width - w) / 2, Y: (size.Height - hgt) / 2, W: w, H: hgt}
}

var modalOpeners = map[string][]string{
	"help":        {"?"},
	"page picker": {"g", "p"},
	"palette":     {":"},
	"quit":        {"ctrl+q"},
}

func TestEveryModalOpensAtTheFixedShareOfTheScreen(t *testing.T) {
	t.Parallel()
	for name, opener := range modalOpeners {
		for _, size := range []values.Size{{Width: 100, Height: 30}, {Width: 137, Height: 41}, {Width: 80, Height: 24}} {
			t.Run(fmt.Sprintf("%s/%dx%d", name, size.Width, size.Height), func(t *testing.T) {
				t.Parallel()
				h := mountModalHarness(t, nil, size)
				h.keys(opener...)
				want := fixedShare(size, 70, 70)
				if got := h.overlay(); got.W != want.W || got.H != want.H {
					t.Fatalf("modal is %dx%d, want the fixed %dx%d (70%% of %dx%d)", got.W, got.H, want.W, want.H, size.Width, size.Height)
				}
			})
		}
	}
}

func TestModalOverAModalKeepsTheFixedSize(t *testing.T) {
	t.Parallel()
	size := values.Size{Width: 100, Height: 30}
	h := mountModalHarness(t, nil, size)
	h.keys("?")
	below := h.overlay()
	h.step(values.CommandEvent{Command: values.Command{Verb: "app.openPagePicker"}})
	if h.screen.Top().Z() != 2 {
		t.Fatalf("the page picker did not stack over help: %s", h.screen.FormatSummary())
	}
	if got := h.overlay(); got != below {
		t.Fatalf("stacked modal is %+v, want the same fixed %+v", got, below)
	}
}

// TestModalListCursorMovesWithoutResizingTheModal covers the bug where a
// content-sized modal measured its list, the list then filled the measured
// height, and the next key made the modal taller. A fixed modal gives the
// list its final height on the opening frame, so the cursor moves on the
// first key and the outer bounds never change.
func TestModalListCursorMovesWithoutResizingTheModal(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"help", "page picker", "palette"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			size := values.Size{Width: 100, Height: 30}
			h := mountModalHarness(t, nil, size)
			h.keys(modalOpeners[name]...)
			bounds, list, opened := h.overlay(), h.listRect(), h.window()
			if want := fixedShare(size, 70, 70); bounds != want {
				t.Fatalf("modal opened at %+v, want %+v", bounds, want)
			}
			if opened.Height != list.H {
				t.Fatalf("opening frame: list window height %d, want the solved list height %d", opened.Height, list.H)
			}
			if opened.Total <= 20 {
				t.Fatalf("list has %d rows; the test needs more than 20 to scroll", opened.Total)
			}
			line, text := h.cursorRow(list)
			check := func(step string, wantCursor int) {
				t.Helper()
				if got := h.overlay(); got != bounds {
					t.Fatalf("%s: modal bounds changed to %+v, want %+v", step, got, bounds)
				}
				if got := h.listRect(); got != list {
					t.Fatalf("%s: list bounds changed to %+v, want %+v", step, got, list)
				}
				win := h.window()
				if win.Cursor != wantCursor || win.Height != opened.Height {
					t.Fatalf("%s: window %+v, want cursor %d and height %d", step, win, wantCursor, opened.Height)
				}
				nextLine, nextText := h.cursorRow(list)
				if nextLine == line && nextText == text {
					t.Fatalf("%s: the drawn cursor row did not change (line %d %q)", step, line, text)
				}
				line, text = nextLine, nextText
			}
			for i := 1; i <= 20; i++ {
				h.keys("j")
				check(fmt.Sprintf("j #%d", i), i)
			}
			for i := 19; i >= 0; i-- {
				h.keys("k")
				check(fmt.Sprintf("k to %d", i), i)
			}
			h.keys("G")
			check("G", opened.Total-1)
		})
	}
}

func TestModalFollowsAResizeOnTheSameFrame(t *testing.T) {
	t.Parallel()
	h := mountModalHarness(t, nil, values.Size{Width: 100, Height: 30})
	h.keys("?", "j", "j")
	for _, size := range []values.Size{{Width: 140, Height: 50}, {Width: 90, Height: 20}} {
		h.size = size
		h.step(values.LayoutEvent{})
		if got, want := h.overlay(), fixedShare(size, 70, 70); got != want {
			t.Fatalf("after resize to %dx%d the modal is %+v, want %+v", size.Width, size.Height, got, want)
		}
		if win, list := h.window(), h.listRect(); win.Height != list.H || win.Cursor != 2 {
			t.Fatalf("after resize to %dx%d: window %+v, want height %d and cursor 2", size.Width, size.Height, win, list.H)
		}
		h.cursorRow(h.listRect())
	}
}

func TestModalSizeSettings(t *testing.T) {
	t.Parallel()
	size := values.Size{Width: 100, Height: 30}
	t.Run("widthPct and heightPct", func(t *testing.T) {
		t.Parallel()
		h := mountModalHarness(t, modalSettings{"modal.widthPct": 50, "modal.heightPct": 40}, size)
		h.keys("?")
		if got, want := h.overlay(), fixedShare(size, 50, 40); got != want {
			t.Fatalf("modal is %+v, want %+v", got, want)
		}
	})
	t.Run("fixedSize off sizes from content", func(t *testing.T) {
		t.Parallel()
		h := mountModalHarness(t, modalSettings{"modal.fixedSize": false, "modal.widthPct": 50, "modal.heightPct": 40}, size)
		h.keys("ctrl+q")
		small := h.overlay()
		h = mountModalHarness(t, modalSettings{"modal.fixedSize": false}, size)
		h.keys("?")
		tall := h.overlay()
		fixed := fixedShare(size, 70, 70)
		if small.H >= tall.H || tall.W == fixed.W || small.W == size.Width*50/100 {
			t.Fatalf("content-sized modals: quit %+v, help %+v; want different heights and no fixed share", small, tall)
		}
	})
}
