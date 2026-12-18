package values

import "unicode"

func textWordClass(r rune) int {
	if unicode.IsSpace(r) {
		return 0
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return 1
	}
	return 2
}

func (t TextInput) FirstNonBlank() TextInput {
	runes := []rune(t.value)
	cursor := t.lineStartIndex()
	for cursor < len(runes) && runes[cursor] != '\n' && unicode.IsSpace(runes[cursor]) {
		cursor++
	}
	return t.move(cursor)
}

func (t TextInput) lineStartIndex() int {
	runes := []rune(t.value)
	cursor := t.cursor
	for cursor > 0 && runes[cursor-1] != '\n' {
		cursor--
	}
	return cursor
}

func (t TextInput) lineEndIndex() int {
	runes := []rune(t.value)
	cursor := t.cursor
	for cursor < len(runes) && runes[cursor] != '\n' {
		cursor++
	}
	return cursor
}

// AtFirstLine reports whether the cursor is on line 0 (no '\n' before cursor).
func (t TextInput) AtFirstLine() bool {
	return t.lineStartIndex() == 0
}

// AtLastLine reports whether the cursor is on the last line (no '\n' at or after cursor).
func (t TextInput) AtLastLine() bool {
	runes := []rune(t.value)
	return t.lineEndIndex() >= len(runes)
}

// LineUp moves the cursor up one line while preserving rune column, clamping to
// the target line length. No-op on the first line.
func (t TextInput) LineUp() TextInput {
	runes := []rune(t.value)
	curStart := t.lineStartIndex()
	if curStart == 0 {
		return t
	}
	col := t.cursor - curStart
	prevEnd := curStart - 1
	prevStart := prevEnd
	for prevStart > 0 && runes[prevStart-1] != '\n' {
		prevStart--
	}
	maxIdx := prevEnd
	if t.mode == "normal" && prevEnd > prevStart {
		maxIdx = prevEnd - 1
	}
	return t.move(min(prevStart+col, maxIdx))
}

// LineDown moves the cursor down one line while preserving rune column, clamping
// to the target line length. No-op on the last line.
func (t TextInput) LineDown() TextInput {
	runes := []rune(t.value)
	curEnd := t.lineEndIndex()
	if curEnd >= len(runes) {
		return t
	}
	col := t.cursor - t.lineStartIndex()
	nextStart := curEnd + 1
	nextEnd := nextStart
	for nextEnd < len(runes) && runes[nextEnd] != '\n' {
		nextEnd++
	}
	maxIdx := nextEnd
	if t.mode == "normal" && nextEnd > nextStart {
		maxIdx = nextEnd - 1
	}
	return t.move(min(nextStart+col, maxIdx))
}

// DocTop moves the cursor to the start of the first line (rune index 0).
func (t TextInput) DocTop() TextInput { return t.move(0) }

// DocBottom moves the cursor to the first non-blank rune of the last line.
func (t TextInput) DocBottom() TextInput {
	runes := []rune(t.value)
	start := len(runes)
	for start > 0 && runes[start-1] != '\n' {
		start--
	}
	cursor := start
	for cursor < len(runes) && runes[cursor] != '\n' && unicode.IsSpace(runes[cursor]) {
		cursor++
	}
	return t.move(cursor)
}

func readlineWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func (t TextInput) wordBackIndex() int {
	runes, cursor := []rune(t.value), t.cursor
	if t.mode != "normal" {
		for cursor > 0 && !readlineWord(runes[cursor-1]) {
			cursor--
		}
		for cursor > 0 && readlineWord(runes[cursor-1]) {
			cursor--
		}
		return cursor
	}
	for cursor > 0 && textWordClass(runes[cursor-1]) == 0 {
		cursor--
	}
	if cursor > 0 {
		class := textWordClass(runes[cursor-1])
		for cursor > 0 && textWordClass(runes[cursor-1]) == class {
			cursor--
		}
	}
	return cursor
}
func (t TextInput) WordBack() TextInput { return t.move(t.wordBackIndex()) }

func (t TextInput) wordForwardIndex(normal bool) int {
	runes, cursor := []rune(t.value), t.cursor
	if normal {
		if cursor < len(runes) {
			class := textWordClass(runes[cursor])
			for cursor < len(runes) && textWordClass(runes[cursor]) == class {
				cursor++
			}
		}
		for cursor < len(runes) && textWordClass(runes[cursor]) == 0 {
			cursor++
		}
	} else {
		for cursor < len(runes) && !readlineWord(runes[cursor]) {
			cursor++
		}
		for cursor < len(runes) && readlineWord(runes[cursor]) {
			cursor++
		}
	}
	return cursor
}
func (t TextInput) WordForward() TextInput { return t.move(t.wordForwardIndex(t.mode == "normal")) }
func (t TextInput) WordEnd() TextInput {
	runes, cursor := []rune(t.value), t.cursor+1
	for cursor < len(runes) && textWordClass(runes[cursor]) == 0 {
		cursor++
	}
	if cursor < len(runes) {
		class := textWordClass(runes[cursor])
		for cursor+1 < len(runes) && textWordClass(runes[cursor+1]) == class {
			cursor++
		}
	}
	return t.move(cursor)
}
func (t TextInput) KillWordBack() TextInput    { return t.kill(t.wordBackIndex(), t.cursor) }
func (t TextInput) KillWordForward() TextInput { return t.kill(t.cursor, t.wordForwardIndex(false)) }

// Find remembers the requested direction even when no match exists.
func (t TextInput) Find(fc FindChar) TextInput {
	t.lastFind = &fc
	if cursor, found := FindInText([]rune(t.value), t.cursor, fc); found {
		return t.move(cursor)
	}
	return t
}
func (t TextInput) RepeatFind(reverse bool) TextInput {
	if t.lastFind == nil {
		return t
	}
	fc := *t.lastFind
	if reverse {
		fc.Forward = !fc.Forward
	}
	if cursor, found := RepeatFindInText([]rune(t.value), t.cursor, fc); found {
		return t.move(cursor)
	}
	return t
}
