package contextitems

import (
	"strings"

	"ofam.dev/mtm-next/internal/markdown"
)

type parsedCodeBlock struct {
	body     string
	language string
}

// extractFencedCodeBlocks parses CommonMark fenced code blocks (backticks or
// tildes, >= 3 chars, 0..3 leading spaces, nested fences, and unclosed fences
// to EOF) from ANSI-stripped lines. It returns the extracted code blocks and
// the remaining lines outside fenced blocks (with blank separators inserted
// where fenced blocks were removed so soft-wrap joining and inline scanning
// never cross a fenced block boundary).
func extractFencedCodeBlocks(lines []string) ([]parsedCodeBlock, []string) {
	var (
		blocks  []parsedCodeBlock
		outside []string

		inFence     bool
		fenceChar   byte
		fenceLen    int
		fenceIndent int
		fenceLang   string
		bodyLines   []string
	)

	flushFence := func() {
		body := strings.TrimRight(strings.Join(bodyLines, "\n"), "\n")
		if strings.TrimSpace(body) != "" {
			blocks = append(blocks, parsedCodeBlock{
				body:     body,
				language: fenceLang,
			})
		}
		inFence = false
		fenceChar = 0
		fenceLen = 0
		fenceIndent = 0
		fenceLang = ""
		bodyLines = nil
		if len(outside) > 0 && outside[len(outside)-1] != "" {
			outside = append(outside, "")
		}
	}

	for _, line := range lines {
		if !inFence {
			if ch, n, indent, lang, ok := markdown.OpenFence(line); ok {
				inFence = true
				fenceChar = ch
				fenceLen = n
				fenceIndent = indent
				fenceLang = lang
				bodyLines = nil
				continue
			}
			outside = append(outside, line)
			continue
		}

		if markdown.ClosesFence(line, fenceChar, fenceLen) {
			flushFence()
			continue
		}
		bodyLines = append(bodyLines, stripIndentSpaces(line, fenceIndent))
	}

	if inFence {
		flushFence()
	}
	return blocks, outside
}

func stripIndentSpaces(line string, maxStrip int) string {
	n := 0
	for n < maxStrip && n < len(line) && line[n] == ' ' {
		n++
	}
	return line[n:]
}

// Each qualifying span contributes its enclosing block once. Standalone
// spans keep their literal value, including escaped inner backticks.
func inlineCodeBlocks(lines []string, rs *Ruleset, navValues map[string]bool, opts Options) []string {
	var out []string
	for _, block := range markdown.Blocks(lines) {
		if value := inlineCodeBlock(block, rs, navValues, opts); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func inlineCodeBlock(s string, rs *Ruleset, navValues map[string]bool, opts Options) string {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		tickLen := j - i

		closeStart, closeEnd := findClosingBacktickRun(s, j, tickLen)
		if closeStart < 0 {
			// Unmatched backtick run: literal text per CommonMark §6.1.
			i = j
			continue
		}

		// Per CommonMark §6.1: line endings become spaces, and if the span
		// starts and ends with a space (and is not all spaces), strip one space
		// from each end.
		raw := strings.ReplaceAll(s[j:closeStart], "\n", " ")
		if len(raw) >= 2 && raw[0] == ' ' && raw[len(raw)-1] == ' ' && strings.Trim(raw, " ") != "" {
			raw = raw[1 : len(raw)-1]
		}
		if !isNavTargetCodeSpan(rs, raw, navValues, opts) {
			if strings.TrimSpace(s[:i]) == "" && strings.TrimSpace(s[closeEnd:]) == "" {
				return raw
			}
			return s
		}
		i = closeEnd
	}
	return ""
}

func findClosingBacktickRun(s string, from, wantLen int) (start, end int) {
	for k := from; k < len(s); {
		if s[k] != '`' {
			k++
			continue
		}
		m := k
		for m < len(s) && s[m] == '`' {
			m++
		}
		if m-k == wantLen {
			return k, m
		}
		k = m
	}
	return -1, -1
}

// isNavTargetCodeSpan reports whether an inline code span is solely a single
// navigable value (one line rule match) or one the line rules already found.
func isNavTargetCodeSpan(rs *Ruleset, body string, navValues map[string]bool, opts Options) bool {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return true
	}
	unprefixed := strings.TrimPrefix(trimmed, "@")
	if navValues[trimmed] || navValues[unprefixed] {
		return true
	}
	if t := trimURLTrailing(trimmed); t != "" && navValues[t] {
		return true
	}
	if t := trimPathTrailing(unprefixed); t != "" && navValues[t] {
		return true
	}
	matches := rs.scanLine(trimmed, 0, opts)
	if len(matches) == 1 {
		m := matches[0]
		if m.Value == trimmed || m.Value == unprefixed || m.Value == trimURLTrailing(trimmed) || m.Value == trimPathTrailing(unprefixed) {
			return true
		}
	}
	return false
}
