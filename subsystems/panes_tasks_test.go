package subsystems_test

import (
	"fmt"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestPanesPageEverywhereTaskOutlineKeys(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	parent := createPortalRecord(t, proto, "task", values.Map{"title": "Parent"})
	// Start with unnumbered siblings. The parent occupies row 1.
	for i := 1; i <= 11; i++ {
		createPortalRecord(t, proto, "task", values.Map{"title": fmt.Sprintf("Child %d", i), "parent": parent.Ref()})
	}
	h := mountPanes(t, proto)
	h.selectRow("Tasks")
	h.key("l")
	for range 9 {
		h.key("j")
	}
	want := visibleTitles(h.collectionList("Tasks"))
	anchor := want[9]
	assertSelection(t, h.collectionList("Tasks").Nav(), anchor)

	help := proto.Actions().Evaluate(values.KeyEvent{}, h.screen).Help()
	for key, hint := range map[string]string{
		"o": "insert below", "O": "insert above", "A": "insert child",
		"i": "rename inline", "r": "rename inline", "a": "rename inline",
	} {
		if !slices.ContainsFunc(help, func(b values.LiveBinding) bool {
			return slices.Equal(b.Keys, []string{key}) && b.Rule.Hint == hint
		}) {
			t.Errorf("Tasks help missing %q for %s", hint, key)
		}
	}

	// The outline cursor is zero-based. Below row 10 is row 11 at child order 10.
	for _, tc := range []struct {
		key, title string
		index      int
	}{
		{"o", "Below", 10},
		{"O", "Above", 9},
	} {
		h.key(tc.key)
		rows := assertInlineOutlineTree(t, proto, h.screen, tc.index)
		if len(rows) != 1 || len(rows[0].Children) < tc.index || rows[0].Children[tc.index-1].Label != "▌" {
			t.Fatalf("%s draft at row %d should be a blank sibling, got %+v", tc.key, tc.index+1, rows)
		}
		h.step(values.KeyEvent{Key: "paste", Text: tc.title})
		h.key("esc")
		list := h.collectionList("Tasks")
		want = slices.Insert(want, tc.index, tc.title)
		assertTitles(t, list.Nav(), want...)
		assertSelection(t, list.Nav(), tc.title)
		sibling, _ := list.Selected()
		assertOutlinePlacement(t, proto, sibling.Ref(), parent.Ref(), fmt.Sprint(tc.index))
		if tc.key == "o" {
			h.key("k")
			assertSelection(t, h.collectionList("Tasks").Nav(), anchor)
		}
	}

	h.key("i")
	h.key("!")
	h.key("esc")
	want[9] = "Above!"
	assertTitles(t, mountPanes(t, proto).collectionList("Tasks").Nav(), want...)
}

func TestPanesPageTaskOutlineKeysStayScoped(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	createPortalRecord(t, proto, "task", values.Map{"title": "Task"})
	createPortalRecord(t, proto, "lane", values.Map{"title": "Lane"})
	for _, tc := range []struct {
		entry, layout, view string
		inline              bool
	}{
		{"Tasks", "table", "table", true},
		{"Tasks", "cards", "cards", true},
		{"Lanes", "collection", "tree", true},
		{"Tasks", "collection", "tree", false},
	} {
		setSetting(t, proto, "panes.collectionView", tc.layout)
		setSetting(t, proto, "outline.inlineEdit", tc.inline)
		h := mountPanes(t, proto)
		if got := h.collectionList(tc.entry).ViewKey(); got != tc.view {
			t.Fatalf("%s view = %q, want %q", tc.entry, got, tc.view)
		}
		h.key("l")
		for _, b := range proto.Actions().Evaluate(values.KeyEvent{}, h.screen).Help() {
			if len(b.Keys) == 1 && (b.Keys[0] == "o" || b.Keys[0] == "i") {
				switch b.Rule.Verb {
				case "outline.createInline", "outline.rename", "task.openLane":
					t.Errorf("%s %s exposes %s on %s", tc.entry, tc.view, b.Rule.Verb, b.Keys[0])
				}
			}
		}
	}
}
