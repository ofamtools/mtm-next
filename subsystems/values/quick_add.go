package values

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// QuickAddParsed is the pure projection of a quick-add draft.
type QuickAddParsed struct {
	Kind         string
	Body         string
	CleanBody    string
	Tags         []string
	ExplicitType bool
	InferredType bool
	PrefixHint   []string
	URL          string
	Domain       string
	Path         string
	IsDir        bool
	Code         string
	Language     string
	Title        string
}

// ParseQuickAdd interprets a draft without reading or changing application state.
func ParseQuickAdd(input string, knownKinds []string, defaultKind string, autoDetect bool) QuickAddParsed {
	if defaultKind == "" {
		defaultKind = "note"
	}
	p := QuickAddParsed{Kind: defaultKind, Body: input}
	aliases := map[string]string{"url": "link", "code": "snippet", "file": "file.ref", "path": "file.ref", "dir": "file.ref", "doc": "document", "ref": "reference"}
	if strings.HasPrefix(input, "/") {
		end := strings.IndexFunc(input, unicode.IsSpace)
		token := strings.TrimPrefix(input, "/")
		if end >= 0 {
			token = input[1:end]
		}
		candidate := token
		if alias, ok := aliases[token]; ok {
			candidate = alias
		}
		if end >= 0 && slices.Contains(knownKinds, candidate) {
			p.Kind, p.ExplicitType, p.Body = candidate, true, strings.TrimLeftFunc(input[end:], unicode.IsSpace)
		} else if end < 0 {
			for _, kind := range knownKinds {
				if strings.HasPrefix(kind, token) || kind == aliases[token] {
					p.PrefixHint = append(p.PrefixHint, kind)
				}
			}
		}
	}
	p.CleanBody, p.Tags = quickAddTags(p.Body)
	body := strings.TrimSpace(p.CleanBody)
	inferred := ""
	lines := strings.Split(body, "\n")
	p.Title = strings.TrimSpace(lines[0])
	if strings.HasPrefix(body, "```") && len(lines) >= 3 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
		p.Language = strings.TrimSpace(strings.TrimPrefix(lines[0], "```"))
		p.Code = strings.Join(lines[1:len(lines)-1], "\n")
		p.Title = strings.TrimSpace(lines[1])
		inferred = "snippet"
	} else if u, err := url.Parse(body); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !strings.ContainsAny(body, " \t\n") {
		p.URL, p.Domain = body, u.Hostname()
		inferred = "link"
		if strings.EqualFold(u.Hostname(), "github.com") && regexp.MustCompile(`^/[^/]+/[^/]+/pull/[0-9]+/?$`).MatchString(u.Path) {
			inferred = "pr"
		}
	} else if strings.HasPrefix(body, "/Users/") || strings.HasPrefix(body, "~/") || strings.HasPrefix(body, "./") || strings.HasPrefix(body, "../") {
		p.Path, p.IsDir, p.Title = body, strings.HasSuffix(body, "/"), path.Base(body)
		inferred = "file.ref"
	}
	if !p.ExplicitType && autoDetect && inferred != "" {
		p.Kind = inferred
		p.InferredType = true
	}
	return p
}

func quickAddTags(body string) (string, []string) {
	var out strings.Builder
	var tags []string
	seen := map[string]bool{}
	codeTicks := 0
	runes := []rune(body)
	for i := 0; i < len(runes); {
		if runes[i] == '`' {
			j := i
			for j < len(runes) && runes[j] == '`' {
				j++
			}
			n := j - i
			if codeTicks == 0 {
				codeTicks = n
			} else if codeTicks == n {
				codeTicks = 0
			}
			out.WriteString(string(runes[i:j]))
			i = j
			continue
		}
		if codeTicks == 0 && runes[i] == '#' && (i == 0 || unicode.IsSpace(runes[i-1])) {
			j := i + 1
			for j < len(runes) && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j]) || runes[j] == '-' || runes[j] == '_') {
				j++
			}
			if j > i+1 && (j == len(runes) || unicode.IsSpace(runes[j])) {
				tag := strings.ToLower(string(runes[i+1 : j]))
				if !seen[tag] {
					tags = append(tags, tag)
					seen[tag] = true
				}
				i = j
				for i < len(runes) && (runes[i] == ' ' || runes[i] == '\t') {
					i++
				}
				continue
			}
		}
		out.WriteRune(runes[i])
		i++
	}
	return strings.TrimSpace(out.String()), tags
}

// QuickAddFields maps content through the target schema's declared properties.
func QuickAddFields(p QuickAddParsed, schema Schema) Map {
	fields := Map{}
	has := func(name string) bool {
		return slices.ContainsFunc(schema.Fields, func(f Field) bool { return f.Name == name })
	}
	put := func(name string, value any) {
		if has(name) {
			fields[name] = value
		}
	}
	title := p.Title
	if title == "" {
		title = strings.Split(p.CleanBody, "\n")[0]
	}
	if p.URL != "" {
		put("url", p.URL)
		put("domain", p.Domain)
	}
	if p.Path != "" {
		put("path", p.Path)
		put("isDir", p.IsDir)
	}
	code := p.Code
	if code == "" {
		code = p.CleanBody
	}
	put("code", code)
	if p.Language != "" {
		put("language", p.Language)
	}
	put("body", p.CleanBody)
	put("title", title)
	if _, tail, ok := strings.Cut(p.CleanBody, "\n"); ok {
		put("description", strings.TrimSpace(tail))
	}
	for _, name := range []string{schema.SummaryField, "title", "name", "value"} {
		if name != "" && has(name) {
			if _, exists := fields[name]; !exists {
				fields[name] = title
			}
			break
		}
	}
	return fields
}
