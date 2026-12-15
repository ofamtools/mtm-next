package ptyhost

import "testing"

func TestInputLineNewlineKeys(t *testing.T) {
	for _, tc := range []struct{ name, key string }{
		{"line feed", "\n"},
		{"Alt carriage return", "\x1b\r"},
		{"Alt line feed", "\x1b\n"},
		{"CSI-u Shift Enter", "\x1b[13;2u"},
		{"CSI-u Alt Enter", "\x1b[13;3u"},
		{"CSI-u Control Enter", "\x1b[13;5u"},
		{"modifyOtherKeys Shift Enter", "\x1b[27;2;13~"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var line InputLine
			if active := line.Record([]byte(tc.key)); !active || !line.Unsubmitted() {
				t.Fatalf("newline after an empty prompt: active=%t, unsubmitted=%t", active, line.Unsubmitted())
			}
			if active := line.Record([]byte("\x1b[13u")); !active || line.Unsubmitted() {
				t.Fatalf("plain CSI-u Enter: active=%t, unsubmitted=%t", active, line.Unsubmitted())
			}
		})
	}
}
