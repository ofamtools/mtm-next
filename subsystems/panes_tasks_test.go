package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestPanesPageEverywhereTaskOutlineKeys(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	parent := createPortalRecord(t, proto, "task", values.Map{"title": "Parent"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Child", "parent": parent.Ref(), "order": 1})
	h := mountPanes(t, proto)
	h.selectRow("Tasks")
	h.key("l")
	h.key("j")
	assertSelection(t, h.collectionList("Tasks").Nav(), "Child")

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

	h.key("o")
	h.step(values.KeyEvent{Key: "paste", Text: "Sibling"})
	h.key("esc")
	list := h.collectionList("Tasks")
	assertSelection(t, list.Nav(), "Sibling")
	sibling, _ := list.Selected()
	assertOutlinePlacement(t, proto, sibling.Ref(), parent.Ref(), "2")

	h.key("i")
	h.key("!")
	h.key("esc")
	if got := loadPrototypeRecord(t, proto, sibling.Ref()).Title(); got != "Sibling!" {
		t.Fatalf("inline edit saved %q, want Sibling!", got)
	}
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
