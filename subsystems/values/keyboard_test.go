package values

import "testing"

func TestDecodeKeyboardCopiesAuthoredPresentation(t *testing.T) {
	source := KeyboardSpec{Rows: []KeyboardRow{{Offset: 2, Keys: []KeyboardKey{{
		Key: "a", ShiftedKey: "A", State: "highlighted", Badge: "1",
		Facts: Map{"lesson": "first"}, Actions: []KeyboardAction{{Label: "Choose", Command: Command{Verb: "lesson.choose", Args: Args{"key": "a"}}}},
	}}}}}
	copy, err := DecodeKeyboard(source)
	if err != nil {
		t.Fatal(err)
	}
	key := &copy.Rows[0].Keys[0]
	if key.Key != "a" || key.ShiftedKey != "A" || copy.Rows[0].Offset != 2 || key.Actions[0].Command.Verb != "lesson.choose" {
		t.Fatalf("decode lost presentation: %+v", copy)
	}
	key.Facts["lesson"] = "changed"
	key.Actions[0].Command.Args["key"] = "b"
	if source.Rows[0].Keys[0].Facts["lesson"] != "first" || source.Rows[0].Keys[0].Actions[0].Command.Args["key"] != "a" {
		t.Fatal("decode aliases caller data")
	}
	if _, err := DecodeKeyboard(Map{"rows": "invalid"}); err == nil {
		t.Fatal("invalid rows accepted")
	}
}
