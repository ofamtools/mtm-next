package shellio

import (
	"strings"
	"unicode"
)

// Quote single-quotes s for a POSIX shell.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Expand replaces $NAME and ${NAME} in line with the shell-quoted value from
// vars. Names vars does not hold and a lone "$" stay as written, so the
// shell still sees its own variables; "$$" yields a literal "$".
func Expand(line string, vars map[string]string) string {
	rs := []rune(line)
	var b strings.Builder
	sub := func(name, written string) {
		if v, ok := vars[name]; ok {
			b.WriteString(Quote(v))
			return
		}
		b.WriteString(written)
	}
	for i := 0; i < len(rs); {
		if rs[i] != '$' || i+1 >= len(rs) {
			b.WriteRune(rs[i])
			i++
			continue
		}
		switch c := rs[i+1]; {
		case c == '$':
			b.WriteRune('$')
			i += 2
		case c == '{':
			j := i + 2
			for j < len(rs) && rs[j] != '}' {
				j++
			}
			if j >= len(rs) {
				b.WriteString(string(rs[i:]))
				return b.String()
			}
			sub(string(rs[i+2:j]), string(rs[i:j+1]))
			i = j + 1
		case isWord(c) && !unicode.IsDigit(c):
			j := i + 1
			for j < len(rs) && isWord(rs[j]) {
				j++
			}
			sub(string(rs[i+1:j]), string(rs[i:j]))
			i = j
		default:
			b.WriteRune('$')
			i++
		}
	}
	return b.String()
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// ExpandHome resolves a leading "~" against home.
func ExpandHome(path, home string) string {
	if home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return strings.TrimRight(home, "/") + "/" + rest
	}
	return path
}
