package values

import (
	"slices"
	"testing"
)

func TestTextInputMultilineLineUpDown(t *testing.T) {
	// Lines:
	// 0: "αβ"     (0..1, '\n' at 2)
	// 1: "界🙂xy"  (3..6, '\n' at 7)
	// 2: ""       (8..8, '\n' at 8)
	// 3: "z"      (9..9)
	const content = "αβ\n界🙂xy\n\nz"

	// Insert mode: preserve column and clamp to line end.
	ins := NewTextInput("multi", "", content, "insert", nil, nil).WithMultiline(true)
	assertText(t, ins.WithCursor(6).LineUp(), content, 2)   // col 3 -> clamped to end of "αβ" (2)
	assertText(t, ins.WithCursor(4).LineUp(), content, 1)   // col 1 -> 'β' (1)
	assertText(t, ins.WithCursor(1).LineUp(), content, 1)   // first line no-op
	assertText(t, ins.WithCursor(5).LineDown(), content, 8) // empty line 2 -> idx 8
	assertText(t, ins.WithCursor(8).LineDown(), content, 9) // line 3 col 0 -> idx 9
	assertText(t, ins.WithCursor(9).LineDown(), content, 9) // last line no-op
	assertText(t, ins.WithCursor(1).LineDown(), content, 4) // col 1 on line 0 -> col 1 on line 1

	// Normal mode: clamps to last character on non-empty lines, preserves empty lines.
	norm := ins.EnterNormal()
	assertText(t, norm.WithCursor(6).LineUp(), content, 1)   // col 3 -> clamped to last char 'β' (1)
	assertText(t, norm.WithCursor(5).LineDown(), content, 8) // empty line 2 -> idx 8
	assertText(t, norm.WithCursor(8).LineDown(), content, 9) // line 3 -> 'z' (9)
	assertText(t, norm.WithCursor(9).LineDown(), content, 9) // last line no-op
	assertText(t, norm.WithCursor(0).LineUp(), content, 0)   // first line no-op

	// Pure & immutable: original buffer is unchanged.
	orig := ins.WithCursor(5)
	_ = orig.LineUp()
	_ = orig.LineDown()
	assertText(t, orig, content, 5)

	// Empty and single-line buffers are safe no-ops.
	empty := NewTextInput("e", "", "", "normal", nil, nil)
	assertText(t, empty.LineUp(), "", 0)
	assertText(t, empty.LineDown(), "", 0)
	single := NewTextInput("s", "", "hello", "normal", nil, nil).WithCursor(2)
	assertText(t, single.LineUp(), "hello", 2)
	assertText(t, single.LineDown(), "hello", 2)
}

func TestTextInputMultilineDocTopBottom(t *testing.T) {
	const content = "  first\nsecond\n  third"
	norm := NewTextInput("doc", "", content, "normal", nil, nil).WithMultiline(true)

	// DocTop moves to rune index 0 from anywhere.
	assertText(t, norm.WithCursor(10).DocTop(), content, 0)
	// DocBottom moves to first non-blank of the last line ("  third" -> 't' at 17).
	assertText(t, norm.WithCursor(0).DocBottom(), content, 17)

	// Last line with no leading whitespace -> start of last line.
	plain := NewTextInput("doc2", "", "one\ntwo\nthree", "normal", nil, nil)
	assertText(t, plain.WithCursor(1).DocBottom(), "one\ntwo\nthree", 8)
	assertText(t, plain.WithCursor(10).DocTop(), "one\ntwo\nthree", 0)

	// Empty buffer and single line.
	empty := NewTextInput("e", "", "", "normal", nil, nil)
	assertText(t, empty.DocTop(), "", 0)
	assertText(t, empty.DocBottom(), "", 0)
	single := NewTextInput("s", "", "  only", "normal", nil, nil)
	assertText(t, single.DocTop(), "  only", 0)
	assertText(t, single.DocBottom(), "  only", 2)
}

func TestTextInputMultilineCapabilitiesExposed(t *testing.T) {
	input := NewTextInput("cap", "", "ab\ncd\nef", "normal", nil, nil).WithMultiline(true)
	var names []string
	for _, cap := range input.Capabilities() {
		names = append(names, cap.Name)
	}
	for _, want := range []string{"text.lineUp", "text.lineDown", "text.docTop", "text.docBottom"} {
		if !slices.Contains(names, want) {
			t.Fatalf("missing capability %q in %v", want, names)
		}
	}
}

func TestTextInputEnterNormalNeverClearsAndExplicitActivation(t *testing.T) {
	const draft = "line one\nline two"

	// Without inactiveMode: EnterNormal keeps text intact.
	plain := NewTextInput("plain", "", draft, "insert", nil, nil).WithMultiline(true)
	norm := plain.EnterNormal()
	if norm.Mode() != "normal" || norm.Value() != draft {
		t.Fatalf("EnterNormal cleared or lost mode: mode=%q value=%q", norm.Mode(), norm.Value())
	}

	// With explicit activation: starts in inactiveMode and stays there across motions.
	explicit := NewTextInput("exp", "", draft, "insert", nil, nil).
		WithMultiline(true).
		WithActivation("normal", true)
	if explicit.Mode() != "normal" {
		t.Fatalf("explicit activation initial mode = %q, want normal", explicit.Mode())
	}
	moved := explicit.DocTop().LineDown().CharForward().LineUp().DocBottom()
	if moved.Mode() != "normal" || moved.Value() != draft {
		t.Fatalf("motions exited normal or changed text: mode=%q value=%q", moved.Mode(), moved.Value())
	}

	// Only explicit insert transitions enter insert mode.
	for _, tc := range []struct {
		name string
		next TextInput
	}{
		{"i", moved.EnterInsert()},
		{"a", moved.Append()},
		{"I", moved.InsertStart()},
		{"A", moved.AppendEnd()},
	} {
		if tc.next.Mode() != "insert" {
			t.Fatalf("%s did not enter insert: mode=%q", tc.name, tc.next.Mode())
		}
		edited := tc.next.Insert("!")
		back := edited.EnterNormal()
		if back.Mode() != "normal" {
			t.Fatalf("%s -> EnterNormal mode = %q, want normal", tc.name, back.Mode())
		}
		if back.Value() != edited.Value() {
			t.Fatalf("%s -> EnterNormal altered text: got %q, want %q", tc.name, back.Value(), edited.Value())
		}
	}
}
