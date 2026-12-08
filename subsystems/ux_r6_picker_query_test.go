package subsystems_test

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func stepAtSize(t *testing.T, proto *subsystems.Prototype, screen values.Screen, ev values.InputEvent, size values.Size) (values.Screen, string) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: size}
	next, frame, _, err := proto.Step(screen, ev, target)
	if err != nil {
		t.Fatalf("step %T at %dx%d: %v", ev, size.Width, size.Height, err)
	}
	return next, rendering.StripEscapes(frame.String())
}

func TestR6PickerSearchVisibleFilterBarMatchCountAndCursorReset(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Verify picker filter bar"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)

	for _, size := range []values.Size{{Width: 120, Height: 38}, {Width: 80, Height: 23}} {
		t.Run(fmt.Sprintf("palette_%dx%d", size.Width, size.Height), func(t *testing.T) {
			palette, plain := stepAtSize(t, proto, origin, values.KeyEvent{Key: ":", Text: ":"}, size)
			reg := paletteRegion(t, palette)
			total := reg.Nav().Items().Len()
			wantInitialCount := fmt.Sprintf("%d/%d", total, total)
			for _, want := range []string{"FILTER", "Type to filter…", wantInitialCount} {
				if !strings.Contains(plain, want) {
					t.Fatalf("initial palette missing %q at %dx%d:\n%s", want, size.Width, size.Height, plain)
				}
			}

			// Type "set": filter bar displays live query + cursor + N/M count and resets cursor to 0.
			cur := palette
			var typedPlain string
			for _, ch := range []string{"s", "e", "t"} {
				cur, typedPlain = stepAtSize(t, proto, cur, values.KeyEvent{Key: ch, Text: ch}, size)
			}
			typedReg := paletteRegion(t, cur)
			visible := typedReg.Nav().VisibleItems().Len()
			if visible == 0 || visible >= total {
				t.Fatalf("typing 'set' left %d of %d rows", visible, total)
			}
			if got := typedReg.Nav().Window().Cursor; got != 0 {
				t.Fatalf("cursor after typing 'set' = %d, want 0 (never stranded mid-list)", got)
			}
			if got := typedReg.Nav().Window().Offset; got != 0 {
				t.Fatalf("viewport offset after typing 'set' = %d, want 0", got)
			}
			wantTypedCount := fmt.Sprintf("%d/%d", visible, total)
			for _, want := range []string{"FILTER", "set▏", wantTypedCount} {
				if !strings.Contains(typedPlain, want) {
					t.Fatalf("filtered palette missing %q:\n%s", want, typedPlain)
				}
			}
			if strings.Contains(typedPlain, "Type to filter…") {
				t.Fatalf("filtered palette still rendered placeholder:\n%s", typedPlain)
			}
			if sel, ok := typedReg.Selected(); ok {
				titleLower := strings.ToLower(sel.Title())
				verbLower := strings.ToLower(sel.Field("verb").DisplayText())
				if !strings.HasPrefix(titleLower, "set") && !strings.HasPrefix(verbLower, "set") {
					t.Fatalf("top match after typing 'set' = %q (%q), want prefix match at row 0", sel.Title(), sel.Field("verb").DisplayText())
				}
			}

			// Down moves cleanly 0 -> 1, Up moves back 1 -> 0.
			if visible >= 2 {
				moved, _ := stepAtSize(t, proto, cur, values.KeyEvent{Key: "down"}, size)
				if got := paletteRegion(t, moved).Nav().Window().Cursor; got != 1 {
					t.Fatalf("down cursor = %d, want 1", got)
				}
				moved, _ = stepAtSize(t, proto, moved, values.KeyEvent{Key: "up"}, size)
				if got := paletteRegion(t, moved).Nav().Window().Cursor; got != 0 {
					t.Fatalf("up cursor = %d, want 0", got)
				}
			}

			// Ctrl+U clears the filter, restores placeholder + full count, and keeps cursor at 0.
			cleared, clearedPlain := stepAtSize(t, proto, cur, values.KeyEvent{Key: "ctrl+u"}, size)
			if got := paletteRegion(t, cleared).Nav().Window().Cursor; got != 0 {
				t.Fatalf("cursor after ctrl+u = %d, want 0", got)
			}
			for _, want := range []string{"FILTER", "Type to filter…", wantInitialCount} {
				if !strings.Contains(clearedPlain, want) {
					t.Fatalf("cleared palette missing %q:\n%s", want, clearedPlain)
				}
			}
		})

		t.Run(fmt.Sprintf("page_picker_%dx%d", size.Width, size.Height), func(t *testing.T) {
			gScreen, _ := stepAtSize(t, proto, origin, values.KeyEvent{Key: "g", Text: "g"}, size)
			picker, plain := stepAtSize(t, proto, gScreen, values.KeyEvent{Key: "p", Text: "p"}, size)
			reg := collectionRegion(t, picker)
			total := reg.Nav().Items().Len()
			wantInitialCount := fmt.Sprintf("%d/%d", total, total)
			for _, want := range []string{"FILTER", "Type to filter…", wantInitialCount} {
				if !strings.Contains(plain, want) {
					t.Fatalf("initial page_picker missing %q at %dx%d:\n%s", want, size.Width, size.Height, plain)
				}
			}

			filtered, fPlain := stepAtSize(t, proto, picker, values.KeyEvent{Key: "paste", Text: "portal"}, size)
			fReg := collectionRegion(t, filtered)
			visible := fReg.Nav().VisibleItems().Len()
			if visible == 0 || visible >= total {
				t.Fatalf("typing 'portal' left %d of %d pages", visible, total)
			}
			if got := fReg.Nav().Window().Cursor; got != 0 {
				t.Fatalf("page_picker cursor after typing 'portal' = %d, want 0", got)
			}
			if sel, ok := fReg.Selected(); !ok || !strings.EqualFold(sel.Title(), "Portal") {
				t.Fatalf("page_picker row 0 after 'portal' = %+v, want Portal", sel)
			}
			wantCount := fmt.Sprintf("%d/%d", visible, total)
			for _, want := range []string{"FILTER", "portal▏", wantCount} {
				if !strings.Contains(fPlain, want) {
					t.Fatalf("filtered page_picker missing %q:\n%s", want, fPlain)
				}
			}
		})
	}
}

func TestR6QueryModalBadgeColumnsSyncAndFocusGlyph(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Sync badge grid", "workStatus": "active"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)

	size120 := values.Size{Width: 120, Height: 38}
	size80 := values.Size{Width: 80, Height: 23}
	size48 := values.Size{Width: 48, Height: 23}
	size180 := values.Size{Width: 180, Height: 40}

	// Open Collection Query Modal at 120x38 (inner width ~68 -> 2 badge columns).
	s, _ := stepAtSize(t, proto, origin, values.KeyEvent{Key: "g", Text: "g"}, size120)
	s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "f", Text: "f"}, size120)

	// Enter query-badges at badge 0; verify universal ▸ focus glyph and zero ▎ badge gutter.
	s, badgesPlain := stepAtSize(t, proto, s, values.KeyEvent{Key: "down"}, size120)
	d := queryDraftAt(t, s)
	if d.Zone() != values.QueryBadges || d.BadgeIndex() != 0 {
		t.Fatalf("down from input = (zone=%v, badge=%d), want (QueryBadges, 0)", d.Zone(), d.BadgeIndex())
	}
	if !strings.Contains(badgesPlain, "▸ [ ] ") {
		t.Fatalf("focused badge pill missing universal ▸ glyph at 120x38:\n%s", badgesPlain)
	}
	if strings.Contains(badgesPlain, "▎ [ ] ") || strings.Contains(badgesPlain, "▎ [✓] ") || strings.Contains(badgesPlain, "▎ [x] ") {
		t.Fatalf("badge row still rendered legacy ▎ gutter:\n%s", badgesPlain)
	}

	// Toggle badge 0 with Space -> renders ▸ [x] <label>.
	s, checkedPlain := stepAtSize(t, proto, s, values.KeyEvent{Key: "space", Text: " "}, size120)
	if !strings.Contains(checkedPlain, "▸ [x] ") {
		t.Fatalf("checked focused badge pill missing ▸ [x] glyph:\n%s", checkedPlain)
	}
	// Untoggle so badge list stays clean.
	s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "space", Text: " "}, size120)

	// Verify 3-column vertical step at 120x38 (80% overlay -> ~92 inner cols -> 3 badge columns):
	// j from row 0 col 0 (badge 0) lands on row 1 col 0 (badge 3), matching the rendered 3-column grid.
	rows3 := d.BadgeRows(3)
	if len(rows3) < 2 || len(rows3[0].Indices) != 3 {
		t.Fatalf("expected >=2 rows of 3 toggle badges, got %+v", rows3)
	}
	wantRow1Col0At120 := rows3[1].Indices[0]
	s, row1Plain := stepAtSize(t, proto, s, values.KeyEvent{Key: "j", Text: "j"}, size120)
	if got := queryDraftAt(t, s).BadgeIndex(); got != wantRow1Col0At120 {
		t.Fatalf("120x38 j from badge 0 = %d (%s), want %d (%s) (3-col sync)",
			got, d.Badges()[got].Value, wantRow1Col0At120, d.Badges()[wantRow1Col0At120].Value)
	}
	if !strings.Contains(row1Plain, "▸ [ ] ") {
		t.Fatalf("focused row 1 badge missing ▸ glyph:\n%s", row1Plain)
	}

	// Resize live from 120x38 -> 80x23 (92% overlay -> ~69 inner cols -> 2 columns) and confirm k/j stay exact.
	rows2 := d.BadgeRows(2)
	if len(rows2) < 2 || len(rows2[0].Indices) != 2 {
		t.Fatalf("expected >=2 rows of 2 toggle badges, got %+v", rows2)
	}
	wantRow1Col0 := rows2[1].Indices[0]
	s, _ = stepAtSize(t, proto, s, values.LayoutEvent{}, size80)
	for queryDraftAt(t, s).BadgeIndex() > 0 {
		s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "h", Text: "h"}, size80)
	}
	s, plain80 := stepAtSize(t, proto, s, values.KeyEvent{Key: "j", Text: "j"}, size80)
	if got := queryDraftAt(t, s).BadgeIndex(); got != wantRow1Col0 {
		t.Fatalf("80x23 j from badge 0 = %d, want %d (2-col sync)", got, wantRow1Col0)
	}
	s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "k", Text: "k"}, size80)
	if got := queryDraftAt(t, s).BadgeIndex(); got != 0 {
		t.Fatalf("80x23 k from row 1 col 0 = %d, want 0", got)
	}
	s, plain80 = stepAtSize(t, proto, s, values.KeyEvent{Key: "j", Text: "j"}, size80)
	if !strings.Contains(plain80, "▸ [ ] ") {
		t.Fatalf("80x23 focused badge missing ▸ glyph:\n%s", plain80)
	}

	// Resize live to narrow 48x23 (1 column): k returns to 1 step up, j moves by 1.
	s, _ = stepAtSize(t, proto, s, values.LayoutEvent{}, size48)
	s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "k", Text: "k"}, size48)
	if got := queryDraftAt(t, s).BadgeIndex(); got != wantRow1Col0-1 {
		t.Fatalf("48x23 (1-col) k from %d = %d, want %d", wantRow1Col0, got, wantRow1Col0-1)
	}
	s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "j", Text: "j"}, size48)
	if got := queryDraftAt(t, s).BadgeIndex(); got != wantRow1Col0 {
		t.Fatalf("48x23 (1-col) j = %d, want %d", got, wantRow1Col0)
	}

	// Resize live to wide 180x40 (4 columns): return to badge 0, then j jumps to row 1 of 4-col grid.
	s, _ = stepAtSize(t, proto, s, values.LayoutEvent{}, size180)
	for queryDraftAt(t, s).BadgeIndex() > 0 {
		s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "h", Text: "h"}, size180)
	}
	rows4 := queryDraftAt(t, s).BadgeRows(4)
	if len(rows4) < 2 {
		t.Fatalf("expected >=2 rows in 4-col grid, got %+v", rows4)
	}
	s, _ = stepAtSize(t, proto, s, values.KeyEvent{Key: "j", Text: "j"}, size180)
	if got := queryDraftAt(t, s).BadgeIndex(); got != rows4[1].Indices[0] {
		t.Fatalf("180x40 (4-col) j from badge 0 = %d, want %d", got, rows4[1].Indices[0])
	}
}
