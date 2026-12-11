package subsystems_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// focusFrame is one painted Details modal: every cell with the SGR state it
// was drawn in, the solved rectangles, and the projected nodes by ID.
type focusFrame struct {
	t     *testing.T
	frame values.Frame
	cells [][]focusCellStyle
	nodes map[string]focusNode
	focus string
}

type focusCellStyle struct {
	glyph string
	sgr   string
}

func (c focusCellStyle) bold() bool {
	bold := false
	parts := strings.Split(strings.TrimSuffix(c.sgr, ";"), ";")
	for i := 0; i < len(parts); i++ {
		switch parts[i] {
		case "", "0", "22":
			bold = false
		case "1":
			bold = true
		case "38", "48", "58":
			if i+4 < len(parts) && parts[i+1] == "2" {
				i += 4
			} else if i+2 < len(parts) && parts[i+1] == "5" {
				i += 2
			}
		}
	}
	return bold
}

type focusNode struct {
	tone  string
	facts map[string]any
}

const (
	detailsModalView = "z1/details_modal/details/view"
	detailsPanel     = "z1/details_modal/details"
	contextPanel     = "z1/details_modal/context"
)

func paintDetailsFocus(t *testing.T, p *subsystems.Prototype, s values.Screen) focusFrame {
	t.Helper()
	tree := p.UI().Project(s)
	frame, err := p.Rendering().Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 40}})
	if err != nil {
		t.Fatal(err)
	}
	out := focusFrame{t: t, frame: frame, nodes: map[string]focusNode{}, focus: tree.FocusID()}
	for _, n := range tree.Nodes() {
		out.nodes[n.ID] = focusNode{tone: n.Tone, facts: n.Facts}
	}
	for _, line := range frame.Lines() {
		var row []focusCellStyle
		style := ""
		for _, token := range previewLineTokens.FindAllString(line, -1) {
			if token[0] == 27 {
				if code := strings.TrimSuffix(strings.TrimPrefix(token, "\x1b["), "m"); code == "" || code == "0" {
					style = ""
				} else {
					style += code + ";"
				}
				continue
			}
			for _, r := range token {
				row = append(row, focusCellStyle{glyph: string(r), sgr: style})
			}
		}
		out.cells = append(out.cells, row)
	}
	return out
}

func (f focusFrame) rect(id string) values.Rect {
	f.t.Helper()
	rect, ok := f.frame.Layout().RectOf(id)
	if !ok || rect.W == 0 || rect.H == 0 {
		f.t.Fatalf("%s has no geometry", id)
	}
	return rect
}

func (f focusFrame) row(id string) []focusCellStyle {
	f.t.Helper()
	rect := f.rect(id)
	return f.cells[rect.Y][rect.X : rect.X+rect.W]
}

func (f focusFrame) text(id string) string {
	var b strings.Builder
	for _, cell := range f.row(id) {
		b.WriteString(cell.glyph)
	}
	return b.String()
}

// colored counts the cells of id drawn with the SGR color code.
func (f focusFrame) colored(id, code string) int {
	count := 0
	for _, cell := range f.row(id) {
		if strings.Contains(cell.sgr, code+";") {
			count++
		}
	}
	return count
}

// tinted reports the one background every cell of id shares, or "".
func (f focusFrame) tinted(id string) string {
	shared := ""
	for i, cell := range f.row(id) {
		at := strings.Index(cell.sgr, "48;2;")
		if at < 0 {
			return ""
		}
		bg := strings.Join(strings.SplitN(cell.sgr[at:], ";", 6)[:5], ";")
		if i > 0 && bg != shared {
			return ""
		}
		shared = bg
	}
	return shared
}

func (f focusFrame) styles(id string) string {
	var b strings.Builder
	for _, cell := range f.row(id) {
		b.WriteString(cell.sgr + "|")
	}
	return b.String()
}

// borderBold reports whether the left border of a region panel is drawn bold,
// which is how a panel shows that it holds the focus.
func (f focusFrame) borderBold(panel string) bool {
	rect := f.rect(panel)
	return f.cells[rect.Y+1][rect.X].bold()
}

func detailsFocusModal(t *testing.T) (*subsystems.Prototype, values.Screen) {
	t.Helper()
	p, rec, _, s := detailsFixture(t)
	s = detailsKey(t, p, s, "g", "")
	s = detailsKey(t, p, s, "i", "")
	left, _ := s.Top().Page().FocusedRegion()
	for _, row := range left.Nav().Items().Items() {
		if row.Ref() == rec.Ref() {
			break
		}
		s = detailsKey(t, p, s, "down", "")
	}
	return p, s
}

func setFocusColor(t *testing.T, p *subsystems.Prototype, preset string) string {
	t.Helper()
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "focus.color"}), "value", preset)
	return previewFocusColor(t, p.Rendering().Resolve("").Color("focus"))
}

func TestDetailsFocusPropertyRowLiveAndParked(t *testing.T) {
	p, onContext := detailsFocusModal(t)
	row := detailsModalView + "/title"
	onDetails := detailsField(t, p, detailsKey(t, p, onContext, "tab", ""), "title")
	parkedScreen := detailsKey(t, p, onDetails, "tab", "")

	setting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "focus.color"})
	presets := values.Args(setting.Raw()).Strings("options")
	seen := map[string]bool{}
	for _, preset := range presets {
		focus := setFocusColor(t, p, preset)
		seen[focus] = true
		idle := paintDetailsFocus(t, p, onContext)
		live := paintDetailsFocus(t, p, onDetails)
		parked := paintDetailsFocus(t, p, parkedScreen)

		if live.focus != row || live.nodes[row].facts["selected"] != true {
			t.Fatalf("%s: focus %q, selected %v", preset, live.focus, live.nodes[row].facts["selected"])
		}
		mark := live.row(row)[0]
		if mark.glyph != "▎" || !strings.Contains(mark.sgr, focus+";") {
			t.Errorf("%s: live row mark %q drawn %q, want ▎ in %s", preset, mark.glyph, mark.sgr, focus)
		}
		if live.tinted(row) == "" {
			t.Errorf("%s: live row has no shared tint: %s", preset, live.styles(row))
		}
		if idle.tinted(row) != "" || idle.colored(row, focus) != 0 {
			t.Errorf("%s: unselected row is tinted or focus colored: %s", preset, idle.styles(row))
		}
		// The gutter is reserved, so the label and value never move.
		if got, want := live.text(row), "▎"+idle.text(row)[1:]; got != want {
			t.Errorf("%s: focus shifted the row\n got %q\nwant %q", preset, got, want)
		}
		if got, want := parked.text(row), "▸"+idle.text(row)[1:]; got != want {
			t.Errorf("%s: parked cursor shifted the row\n got %q\nwant %q", preset, got, want)
		}
		if parked.focus == row || parked.nodes[row].facts["selected"] != true {
			t.Fatalf("%s: parked row is the focus target or lost its cursor", preset)
		}
		if parked.tinted(row) == "" || parked.colored(row, focus) != 0 {
			t.Errorf("%s: parked row needs a tint without the live focus color: %s", preset, parked.styles(row))
		}
		if parked.styles(row) == live.styles(row) {
			t.Errorf("%s: parked and live rows are drawn alike", preset)
		}
		// The region panels trade the focus with the row.
		if !live.borderBold(detailsPanel) || live.borderBold(contextPanel) {
			t.Errorf("%s: Properties does not hold the panel focus", preset)
		}
		if parked.borderBold(detailsPanel) || !parked.borderBold(contextPanel) {
			t.Errorf("%s: Context Chain does not hold the panel focus", preset)
		}
		if parked.colored(detailsModalView, focus) != 0 {
			t.Errorf("%s: live focus color inside Properties while Context Chain has the focus", preset)
		}
	}
	if len(seen) < len(presets)-1 {
		t.Fatalf("focus.color presets collapse to %d colors", len(seen))
	}
}

func TestDetailsFocusToggleBadgeStates(t *testing.T) {
	p, onContext := detailsFocusModal(t)
	focus := setFocusColor(t, p, "cyan")
	onBadge := detailsKey(t, p, onContext, "tab", "")
	offBadge := detailsField(t, p, onBadge, "title")

	live := paintDetailsFocus(t, p, onBadge)
	badge := live.focus
	if live.nodes[badge].facts["toggle"] != true {
		t.Fatalf("first property %s is not a toggle badge", badge)
	}
	parked := paintDetailsFocus(t, p, onContext)
	idle := paintDetailsFocus(t, p, offBadge)
	for name, state := range map[string]focusFrame{"live": live, "parked": parked, "idle": idle} {
		node := state.nodes[badge]
		if node.tone == "focus" || node.tone == "" {
			t.Errorf("%s badge tone %q is not its own semantic tone", name, node.tone)
		}
		if node.facts["selected"] != (name != "idle") {
			t.Errorf("%s badge selected fact is %v", name, node.facts["selected"])
		}
		if state.text(badge) != live.text(badge) {
			t.Errorf("%s badge text moved: %q", name, state.text(badge))
		}
	}
	if live.colored(badge, focus) == 0 {
		t.Errorf("focused badge lacks the focus color: %s", live.styles(badge))
	}
	if parked.colored(badge, focus) != 0 || idle.colored(badge, focus) != 0 {
		t.Errorf("badge shows live focus without holding it:\nparked %s\nidle %s", parked.styles(badge), idle.styles(badge))
	}
	if parked.styles(badge) == idle.styles(badge) || parked.styles(badge) == live.styles(badge) {
		t.Errorf("parked badge is not distinct from idle and live")
	}
	if parked.colored(detailsModalView, focus) != 0 {
		t.Error("live focus color inside Properties while Context Chain has the focus")
	}
}

func TestDetailsFocusInlineEditKeepsInputCursor(t *testing.T) {
	p, onContext := detailsFocusModal(t)
	setFocusColor(t, p, "cyan")
	row := detailsModalView + "/title"
	onRow := detailsField(t, p, detailsKey(t, p, onContext, "tab", ""), "title")
	idle := paintDetailsFocus(t, p, onContext)
	editing := paintDetailsFocus(t, p, detailsKey(t, p, onRow, "e", ""))

	if editing.focus != row+"/input" || editing.nodes[row].facts["editing"] != true {
		t.Fatalf("edit focus %q", editing.focus)
	}
	input := editing.rect(row + "/input")
	x, y, shape := editing.frame.Cursor()
	if shape != "bar" || y != input.Y || x <= input.X || x > input.X+input.W {
		t.Errorf("input cursor at %d,%d (%s), input %+v", x, y, shape, input)
	}
	if mark := editing.row(row + "/input")[0].glyph; mark != "▎" {
		t.Errorf("input lost its focus bar: %q", mark)
	}
	label := row + "/label"
	if editing.text(label) != idle.text(label) {
		t.Errorf("label moved: %q", editing.text(label))
	}
	lit := editing.row(label)[0].sgr
	if lit == idle.row(label)[0].sgr || !editing.row(label)[0].bold() {
		t.Errorf("label not brightened while editing: %q, idle %q", lit, idle.row(label)[0].sgr)
	}
}

// Every bundled palette keeps the live row (selected) and the parked cursor
// (selected.inactive) apart under every focus.color preset.
func TestDetailsFocusThemeTonesAcrossPalettes(t *testing.T) {
	p, _ := detailsFocusModal(t)
	themes, err := p.Config().Query(values.QuerySpec{Kind: "theme"})
	if err != nil || themes.Len() == 0 {
		t.Fatalf("no bundled themes: %v", err)
	}
	setting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "focus.color"})
	for _, preset := range values.Args(setting.Raw()).Strings("options") {
		mustSet(t, setting, "value", preset)
		for _, rec := range themes.Items() {
			name := rec.Ref().ID
			theme := p.Rendering().Resolve(name)
			focus := theme.Color("focus")
			live, parked := theme.Tone("selected"), theme.Tone("selected.inactive")
			if live.Fg != focus || live.Bg == "" {
				t.Errorf("%s/%s: selected %+v does not carry focus %s on a tint", name, preset, live, focus)
			}
			if parked.Bg == "" || parked.Fg == focus || parked == live {
				t.Errorf("%s/%s: selected.inactive %+v reads as live focus", name, preset, parked)
			}
			if got := theme.Tone("focus.indicator").Fg; got != focus {
				t.Errorf("%s/%s: focus.indicator is %s, want %s", name, preset, got, focus)
			}
			if got := theme.Tone("focus.title").Fg; got != focus {
				t.Errorf("%s/%s: focus.title is %s, want %s", name, preset, got, focus)
			}
			if got := theme.Tone("focus.fg"); got.Fg == "" || !got.Bold {
				t.Errorf("%s/%s: focus.fg %+v does not brighten a label", name, preset, got)
			}
			if ratio := contrastRatio(t, parked.Fg, parked.Bg); ratio < 4.5 {
				t.Errorf("%s/%s: parked row contrast %.2f", name, preset, ratio)
			}
			// The live row is bold on the stepped selection surface: a
			// preset from the global layer keeps the 3:1 bold-text floor,
			// and the palette's own focus role keeps full 4.5:1.
			floor := 3.0
			if preset == "theme" {
				floor = 4.5
			}
			if ratio := contrastRatio(t, live.Fg, live.Bg); (theme.Dark || preset == "theme") && ratio < floor {
				t.Errorf("%s/%s: live row contrast %.2f", name, preset, ratio)
			}
			if !live.Bold {
				t.Errorf("%s/%s: live row %+v is not bold", name, preset, live)
			}
		}
	}
}

func contrastRatio(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := relativeLuminance(t, a), relativeLuminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relativeLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
	if err != nil {
		t.Fatalf("invalid color %q: %v", hex, err)
	}
	channel := func(v uint64) float64 {
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(n>>16) + 0.7152*channel(n>>8&255) + 0.0722*channel(n&255)
}
