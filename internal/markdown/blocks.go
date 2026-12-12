// Package markdown identifies source blocks for extraction and preview.
package markdown

import "strings"

// Blocks separates paragraphs, headings, pipe tables and fenced code.
// It preserves delimiters, indentation and blank lines within fences.
func Blocks(lines []string) []string {
	var blocks []string
	for start := 0; start < len(lines); {
		line := strings.TrimSpace(lines[start])
		if line == "" {
			start++
			continue
		}
		end := start + 1
		if marker, width, _, _, ok := OpenFence(lines[start]); ok {
			for end < len(lines) {
				end++
				if ClosesFence(lines[end-1], marker, width) {
					break
				}
			}
		} else if !heading(line) {
			table := strings.HasPrefix(line, "|")
			for end < len(lines) {
				next := strings.TrimSpace(lines[end])
				if next == "" || heading(next) || strings.HasPrefix(next, "|") != table {
					break
				}
				if _, _, _, _, ok := OpenFence(lines[end]); ok {
					break
				}
				end++
			}
		}
		blocks = append(blocks, strings.Join(lines[start:end], "\n"))
		start = end
	}
	return blocks
}

func heading(line string) bool {
	hashes := len(line) - len(strings.TrimLeft(line, "#"))
	return hashes > 0 && hashes <= 6 && (hashes == len(line) || line[hashes] == ' ' || line[hashes] == '\t')
}

// OpenFence checks whether line opens a CommonMark fenced code block.
func OpenFence(line string) (ch byte, fenceLen, indent int, lang string, ok bool) {
	indent = countLeadingSpaces(line)
	if indent > 3 || indent >= len(line) {
		return 0, 0, 0, "", false
	}
	ch = line[indent]
	if ch != '`' && ch != '~' {
		return 0, 0, 0, "", false
	}
	i := indent
	for i < len(line) && line[i] == ch {
		i++
	}
	fenceLen = i - indent
	if fenceLen < 3 {
		return 0, 0, 0, "", false
	}
	info := line[i:]
	// CommonMark §4.5: backtick fence info strings cannot contain backticks.
	if ch == '`' && strings.IndexByte(info, '`') >= 0 {
		return 0, 0, 0, "", false
	}
	if fields := strings.Fields(info); len(fields) > 0 {
		lang = fields[0]
	}
	return ch, fenceLen, indent, lang, true
}

// ClosesFence checks whether line closes an open CommonMark fenced code block.
func ClosesFence(line string, fenceChar byte, minLen int) bool {
	indent := countLeadingSpaces(line)
	if indent > 3 || indent >= len(line) || line[indent] != fenceChar {
		return false
	}
	i := indent
	for i < len(line) && line[i] == fenceChar {
		i++
	}
	if i-indent < minLen {
		return false
	}
	return strings.TrimSpace(line[i:]) == ""
}

func countLeadingSpaces(line string) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}
