package subsystems

import (
	"cmp"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

func (p *Prototype) registerHintSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["region.hints"] = p.stepRegionHints
	steps["hints.selection"] = p.stepHintSelection
}

func (p *Prototype) stepRegionHints(rs values.RunState, _ values.Args) values.RunState {
	screen := rs.Screen()
	page, region := screen.Top().Page().FocusedLeaf()
	cwd := p.filesystem.CurrentDir()
	var lines []string
	var paneID string
	var focused values.Record
	var focusedRef values.Ref
	includeFocused := p.settings.Bool("hints.includeFocusedRefs", true)
	if terminal, ok := page.TerminalRegion(region); ok {
		paneID = terminal.PaneID()
		if buffer, ok := screen.TerminalBuffer(paneID); ok {
			lines = append(buffer.Scrollback(), buffer.Lines()...)
		}
		paneRef := values.Ref{Kind: "pane", ID: paneID}
		pane, loadErr := p.reader.Load(paneRef)
		if loadErr == nil {
			if dir := pane.Field("cwd").DisplayText(); dir != "" {
				cwd = dir
			}
		}
		if includeFocused {
			focused, focusedRef = pane, paneRef
		}
	} else {
		var err error
		lines, err = p.projectedRegionLines(screen, region)
		if err != nil {
			return rs.Fail(err)
		}
		if includeFocused {
			for _, scope := range page.FocusedPath() {
				if record, ok := scope.(values.Record); ok {
					focused, focusedRef = record, record.Ref()
					break
				}
			}
		}
	}

	title := "Hints"
	if region.Title() != "" {
		title += " · " + region.Title()
	}
	contextLines := p.settings.Int("hints.previewContextLines", 5)
	return rs.WithValue("", values.Map{
		"title": title,
		"items": extractRegionHints(p.reader, lines, contextLines, focused, focusedRef),
		"pane":  paneID,
		"cwd":   cwd,
	})
}

// projectedRegionLines uses the active region's projected content. Markdown
// has source lines of its own; other views use the shared text surface.
func (p *Prototype) projectedRegionLines(screen values.Screen, region values.Region) ([]string, error) {
	tree := p.UI().Project(screen)
	prefix := values.LayerNodePrefix(screen.Top().Z())
	nodes := tree.Nodes()
	for i := len(nodes) - 1; i >= 0; i-- {
		node := nodes[i]
		focused, _ := node.Facts["focused"].(bool)
		container, _ := node.Facts["focusRegion"].(bool)
		if !focused || !container || node.Ref == nil || node.Ref.ID != region.ID() || !strings.HasPrefix(node.ID, prefix) {
			continue
		}
		for _, content := range node.Children {
			if content.ID != node.ID+"/view" {
				continue
			}
			if markdown, ok := content.Props["markdown"].(string); ok {
				return strings.Split(markdown, "\n"), nil
			}
			if len(content.Children) == 1 {
				if markdown, ok := content.Children[0].Props["markdown"].(string); ok {
					return strings.Split(markdown, "\n"), nil
				}
			}
			size := screen.Size()
			if rect, ok := screen.Layout().InnerRectOf(node.ID); ok {
				size = values.Size{Width: rect.W, Height: rect.H}
			}
			subtree := viewtree.New(content, tree.FocusID(), tree.ContextChain(), nil, screen)
			frame, err := p.Rendering().Paint(subtree, values.RenderTarget{
				Surface: values.SurfaceText, Theme: screen.Theme(), Size: size,
			})
			return frame.Lines(), err
		}
	}
	return nil, nil
}

type hintMatch struct {
	kind       string
	value      string
	start, end int
	ref        values.Ref
}

var hintPatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"url", regexp.MustCompile(`(?i)https?://[^\s<>"'\x60]+`)},
	{"pr", regexp.MustCompile(`(?:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)?#[0-9]+\b`)},
	{"path", regexp.MustCompile(`(?:~?/|\.{1,2}/)[^\s<>"'\x60|]+|[\pL\pN_.-]+/(?:[\pL\pN_.-]+/)*[\pL\pN_.-]+\.[\pL\pN_-]+(?::[0-9]+)?`)},
	{"ref", regexp.MustCompile(`[A-Za-z][A-Za-z0-9_.-]*:[A-Za-z0-9_][A-Za-z0-9_.-]*`)},
	{"code", regexp.MustCompile("`[^`]+?`")},
}

func matchHints(line string, knownKind func(string) bool) []hintMatch {
	var matches []hintMatch
	for _, pattern := range hintPatterns {
		for _, span := range pattern.re.FindAllStringIndex(line, -1) {
			start, end := span[0], span[1]
			value := line[start:end]
			if pattern.kind == "code" {
				value = strings.TrimSpace(value[1 : len(value)-1])
				if start > 0 && line[start-1] == '`' || end < len(line) && line[end] == '`' {
					continue
				}
			} else {
				if prev, _ := utf8.DecodeLastRuneInString(line[:start]); unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' {
					continue
				}
				value = trimHintSuffix(value)
			}
			if value == "" || slices.ContainsFunc(matches, func(prior hintMatch) bool {
				return prior.value == value && start <= prior.start && end >= prior.end ||
					pattern.kind != "code" && start < prior.end && end > prior.start
			}) {
				continue
			}
			match := hintMatch{kind: pattern.kind, value: value, start: start, end: end}
			if pattern.kind == "ref" {
				match.ref, _ = values.ParseRef(value)
				if !knownKind(match.ref.Kind) {
					continue
				}
			}
			matches = append(matches, match)
		}
	}
	slices.SortStableFunc(matches, func(a, b hintMatch) int { return cmp.Compare(b.start, a.start) })
	return matches
}

func trimHintSuffix(value string) string {
	value = strings.TrimRight(value, ".,;!?")
	for len(value) > 0 {
		last := value[len(value)-1:]
		index := strings.Index(")]}", last)
		if index < 0 || strings.Count(value, "([{"[index:index+1]) >= strings.Count(value, last) {
			break
		}
		value = strings.TrimRight(value[:len(value)-1], ".,;!?")
	}
	return value
}

var hintPathLine = regexp.MustCompile(`:[0-9]+$`)

func normalizedHint(match hintMatch) string {
	if match.kind == "path" {
		path := hintPathLine.ReplaceAllString(match.value, "")
		return filepath.Clean(path) + match.value[len(path):]
	}
	if match.kind == "url" {
		if parsed, err := url.Parse(match.value); err == nil {
			parsed.Host = strings.ToLower(parsed.Host)
			return parsed.String()
		}
	}
	return match.value
}

func focusedHintRefs(reader values.GraphReader, focused values.Record, ref values.Ref) []values.Ref {
	if ref.Kind == "" || ref.ID == "" {
		return nil
	}
	refs := []values.Ref{ref}
	if focused.Ref().IsZero() {
		return refs
	}
	schema := focused.Schema()
	schema.Fields = focused.Fields()
	values.WalkReferences(focused.Raw(), schema, reader, func(_ string, _ values.Field, target values.Ref, _ values.Map) {
		refs = append(refs, target)
	})
	// The graph also stores immediate links, such as a lane's claim on a pane.
	relations, _ := focused.WithReader(reader).Relations()
	for _, relation := range relations {
		refs = append(refs, relation.Target)
	}
	return refs
}

func describeHintRef(row values.Map, ref values.Ref, record values.Record) {
	description := ref.Kind + " · (not in current DB)"
	if record.Ref() == ref {
		title := record.Title()
		row["recordTitle"] = title
		description = ref.Kind + " · " + strings.Join(strings.Fields(rendering.StripEscapes(title)), " ")
	}
	row["description"] = description
}

func extractRegionHints(reader values.GraphReader, lines []string, contextLines int, focused values.Record, focusedRef values.Ref) []values.Map {
	clean := make([]string, len(lines))
	for i, line := range lines {
		clean[i] = rendering.StripEscapes(strings.TrimSuffix(line, "\r"))
	}
	contextLines = min(max(0, contextLines), len(clean))
	var items []values.Map
	seen := make(map[string]bool)
	kinds := make(map[string]bool)
	knownKind := func(kind string) bool {
		if known, ok := kinds[kind]; ok {
			return known
		}
		_, known := reader.Schema(kind)
		kinds[kind] = known
		return known
	}
	for _, ref := range focusedHintRefs(reader, focused, focusedRef) {
		text := ref.String()
		if ref.Kind == "" || ref.ID == "" || seen[text] {
			continue
		}
		seen[text] = true
		row := values.Map{"title": text, "value": text, "hintKind": "ref", "source": "focused"}
		record := focused
		if ref != focusedRef {
			record, _ = reader.Load(ref)
		}
		describeHintRef(row, ref, record)
		row["body"] = fmt.Sprintf("`%s`\n\n%s", text, row["description"])
		items = append(items, row)
	}
	for line := len(clean) - 1; line >= 0; line-- {
		for _, match := range matchHints(clean[line], knownKind) {
			key := normalizedHint(match)
			if seen[key] {
				continue
			}
			seen[key] = true
			row := values.Map{
				"title": match.value, "value": match.value, "hintKind": match.kind,
				"line": line + 1, "body": hintPreview(clean, line, contextLines, match),
			}
			if !match.ref.IsZero() {
				record, _ := reader.Load(match.ref)
				describeHintRef(row, match.ref, record)
				row["body"] = fmt.Sprintf("%s\n\n%s", row["description"], row["body"])
			}
			items = append(items, row)
		}
	}
	return items
}

func hintPreview(lines []string, matchLine, contextLines int, match hintMatch) string {
	var body strings.Builder
	fence := "`"
	for strings.Contains(match.value, fence) {
		fence += "`"
	}
	fmt.Fprintf(&body, "**%s · line %d**  %s %s %s\n\n~~~text\n", match.kind, matchLine+1, fence, match.value, fence)
	first := max(0, matchLine-contextLines)
	last := min(len(lines)-1, matchLine+contextLines)
	width := len(strconv.Itoa(last + 1))
	for line := first; line <= last; line++ {
		marker := " "
		if line == matchLine {
			marker = "▶"
		}
		fmt.Fprintf(&body, "%s %*d  %s\n", marker, width, line+1, lines[line])
	}
	body.WriteString("~~~")
	return body.String()
}

func (p *Prototype) stepHintSelection(rs values.RunState, args values.Args) values.RunState {
	row, err := p.readStepRecord(args, "record")
	if err != nil {
		return rs.Fail(fmt.Errorf("select a hint"))
	}
	text := row.Field("value").DisplayText()
	kind := row.Field("hintKind").DisplayText()
	if text == "" || kind == "" {
		return rs.Fail(fmt.Errorf("select a hint"))
	}
	defaultAction := p.settings.String("hints.defaultAction", "copy")
	if kind == "ref" {
		defaultAction = p.settings.String("hints.refDefaultAction", "open")
	}
	action := args.String("action", defaultAction)
	screen := rs.Screen()
	route := values.Args(screen.Top().Page().Route().Params)
	selection := values.Map{"action": action, "text": text, "kind": kind}

	switch action {
	case "paste":
		origin := screen.Pop()
		page, region := origin.Top().Page().FocusedLeaf()
		if terminal, ok := page.TerminalRegion(region); ok && terminal.PaneID() == route.String("pane", "") {
			selection["action"] = "send"
		} else if _, ok := region.Input(); ok {
			selection["action"] = "insert"
		} else {
			selection["action"] = "copy"
		}
	case "open", "reveal":
		if action == "reveal" && kind != "path" {
			return rs.Fail(fmt.Errorf("select a path to reveal"))
		}
		if action == "open" {
			selection["action"] = "openURI"
		}
		switch kind {
		case "url":
			selection["uri"] = text
		case "path":
			path := hintPathLine.ReplaceAllString(text, "")
			handle := filesystem.HandleAt(path, route.String("cwd", p.filesystem.CurrentDir()), "")
			if err := handle.Err(); err != nil {
				return rs.Fail(err)
			}
			path = handle.LocalPath()
			if action == "reveal" {
				path = filepath.Dir(path)
			}
			selection["uri"] = path
		case "ref":
			selection["action"] = "openRecord"
			selection["ref"] = text
		case "pr":
			repo, number, _ := strings.Cut(text, "#")
			if repo == "" {
				return rs.Fail(fmt.Errorf("open a pull request with its owner/repository"))
			}
			selection["uri"] = "https://github.com/" + repo + "/pull/" + number
		default:
			return rs.Fail(fmt.Errorf("select a URL, path, pull request or record to open"))
		}
	case "copy":
	default:
		return rs.Fail(fmt.Errorf("unknown hint action %q", action))
	}
	return rs.WithValue("", selection)
}
