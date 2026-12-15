package values

import "testing"

func TestEmptyFieldValue(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		empty bool
	}{
		{"nil", nil, true},
		{"empty text", "", true},
		{"whitespace text", " ", false},
		{"empty slice", []Ref{}, true},
		{"nil slice", []string(nil), true},
		{"populated slice", []any{nil}, false},
		{"empty map", Map{}, true},
		{"populated map", map[string]bool{"flag": false}, false},
		{"zero ref", Ref{}, true},
		{"existing ref", Ref{"example", "one"}, false},
		{"false", false, false},
		{"zero integer", 0, false},
		{"zero decimal", 0.0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isEmptyFieldValue(tc.value); got != tc.empty {
				t.Fatalf("empty = %t, want %t", got, tc.empty)
			}
		})
	}
}
