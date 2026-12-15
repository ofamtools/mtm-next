package ptyhost

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// InputLine tracks whether keyboard writes may have left an unsubmitted line.
// It tracks input events, without interpreting the foreground app's editor.
type InputLine struct {
	unsubmitted bool
	pasting     bool
}

func (l InputLine) Unsubmitted() bool { return l.unsubmitted }

// Clear records that the foreground app has finished processing the input.
func (l *InputLine) Clear() { *l = InputLine{} }

// Record reads events in wire order and reports actual keyboard activity.
// Paste bytes stay text even when they contain a newline or a control byte.
func (l *InputLine) Record(raw []byte) bool {
	const pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"
	active := false
	for input := string(raw); len(input) > 0; {
		if l.pasting {
			end := strings.Index(input, pasteEnd)
			l.unsubmitted = true
			if end < 0 {
				return true
			}
			l.pasting, active = false, true
			input = input[end+len(pasteEnd):]
			continue
		}
		if len(input) >= 3 && strings.HasPrefix(input, "\x1bO") && input[2] >= '@' && input[2] <= '~' {
			// Application cursor and function keys use SS3 plus a final byte.
			input = input[3:]
			active = true
			continue
		}
		// Alt+Enter is one key, though the ANSI decoder treats ESC and CR/LF
		// as separate controls.
		if strings.HasPrefix(input, "\x1b\r") || strings.HasPrefix(input, "\x1b\n") {
			l.unsubmitted, active = true, true
			input = input[2:]
			continue
		}
		seq, _, consumed, _ := ansi.DecodeSequenceWc(input, ansi.NormalState, nil)
		input = input[consumed:]
		switch {
		case seq == "\x1b[I" || seq == "\x1b[O", strings.HasPrefix(seq, "\x1b[<"):
			// Focus reports and SGR mouse reports are not keyboard activity.
			continue
		case seq == "\x1b[M" && len(input) >= 3:
			input = input[3:] // traditional X10 mouse report
			continue
		case seq == pasteStart:
			l.pasting = true
			l.unsubmitted = true
		case seq == "\r" || seq == "\x1b[13u" || seq == "\x03" || seq == "\x15" || seq == "\x04":
			l.unsubmitted = false
		case seq == "\n",
			strings.HasPrefix(seq, "\x1b[13;") && strings.HasSuffix(seq, "u"),
			strings.HasPrefix(seq, "\x1b[27;") && strings.HasSuffix(seq, ";13~"):
			// Literal LF, modified CSI-u Enter and modifyOtherKeys Enter.
			l.unsubmitted = true
		default:
			r, _ := utf8.DecodeRuneInString(seq)
			if r >= ' ' && r != 0x7f {
				l.unsubmitted = true
			}
		}
		active = true
	}
	return active
}
