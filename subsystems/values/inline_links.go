package values

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// InlineLink is a followable target and its half-open byte span in the source.
type InlineLink struct {
	Label     string
	Target    string
	TargetRef Ref
	Kind      string
	StartCol  int
	EndCol    int
}

const inlineRefPattern = `[\pL_][\pL\pN_.-]*:[\pL\pN_](?:[\pL\pN_./-]*[\pL\pN_/-])?`

var (
	inlineRef    = regexp.MustCompile(`^(?:` + inlineRefPattern + `)$`)
	inlineTokens = regexp.MustCompile(`\[\[([^\]\r\n]+)\]\]|` +
		`\[((?:[^\[\]\r\n]|\[[^\[\]\r\n]*\])*)\]\(((?:[^()\r\n]|\([^()\r\n]*\))*)\)|` +
		`(?i:https?)://[^\s<>"\x60]+|` + inlineRefPattern)
)

// ExtractLinks returns non-overlapping link spans in source order.
func ExtractLinks(source string) []InlineLink {
	return extractLinks(source, false)
}

func extractLinks(source string, localAnchors bool) []InlineLink {
	var links []InlineLink
	for _, span := range inlineTokens.FindAllStringSubmatchIndex(source, -1) {
		start, end := span[0], span[1]
		token := source[start:end]
		var label, target string
		switch {
		case span[2] >= 0:
			target, label, _ = strings.Cut(source[span[2]:span[3]], "|")
			if !inlineRef.MatchString(strings.TrimSpace(target)) {
				if !localAnchors {
					continue
				}
				target = "#" + strings.TrimSpace(target)
			}
		case span[4] >= 0:
			label, target = source[span[4]:span[5]], source[span[6]:span[7]]
		default:
			if start > 0 {
				previous, _ := utf8.DecodeLastRuneInString(source[:start])
				if unicode.IsLetter(previous) || unicode.IsNumber(previous) || strings.ContainsRune("_.-", previous) {
					continue
				}
			}
			target = trimBareLink(token)
			end = start + len(target)
		}
		link, ok := classifyInlineLink(target)
		if localAnchors && strings.HasPrefix(target, "#") && len(target) > 1 {
			link = InlineLink{Kind: "anchor", Target: target, Label: strings.TrimPrefix(target, "#")}
			ok = true
		}
		if !ok {
			continue
		}
		if label != "" {
			link.Label = label
		}
		link.StartCol, link.EndCol = start, end
		links = append(links, link)
	}
	return links
}

func trimBareLink(token string) string {
	for {
		token = strings.TrimRight(token, `.,;:!?"'`)
		if token == "" {
			break
		}
		close := token[len(token)-1:]
		index := strings.Index(")]}", close)
		if index < 0 || strings.Count(token, "([{"[index:index+1]) >= strings.Count(token, close) {
			break
		}
		token = token[:len(token)-1]
	}
	return token
}

func classifyInlineLink(target string) (InlineLink, bool) {
	target = strings.TrimSpace(target)
	link := InlineLink{Label: target, Target: target}
	switch {
	case inlineRef.MatchString(target):
		link.Kind = "record"
		link.TargetRef, _ = ParseRef(target)
	case strings.HasPrefix(target, "/"), strings.HasPrefix(target, "./"), strings.HasPrefix(target, "~/"):
		link.Kind = "file"
	default:
		parsed, err := url.Parse(target)
		if err != nil || parsed.Host == "" || strings.ContainsAny(target, " \t\r\n") ||
			(!strings.EqualFold(parsed.Scheme, "https") && !strings.EqualFold(parsed.Scheme, "http")) {
			return InlineLink{}, false
		}
		link.Kind = "url"
	}
	return link, true
}

var linkTextFields = []string{"title", "notes", "body", "summary", "description"}
var linkTargetFields = []string{"target", "url", "path", "value"}

// recordLink retains where a span came from and the offset of that field line.
type recordLink struct {
	InlineLink
	field      string
	line       int
	lineOffset int
}

// ExtractRecordLinks returns links in the supplied fields' order, followed by
// distinct targets from the record's target properties.
func ExtractRecordLinks(rec Record, fields []string) []InlineLink {
	var links []InlineLink
	for _, link := range extractRecordLinks(rec, fields) {
		links = append(links, link.InlineLink)
	}
	return links
}

func extractRecordLinks(rec Record, fields []string) []recordLink {
	if len(fields) == 0 {
		fields = linkTextFields
	}
	var links []recordLink
	seen := map[string]bool{}
	for _, field := range fields {
		value, _ := rec.Field(field).Value.(string)
		offset := 0
		for line, source := range strings.Split(value, "\n") {
			for _, link := range ExtractLinks(source) {
				seen[link.Target] = true
				link.StartCol += offset
				link.EndCol += offset
				links = append(links, recordLink{InlineLink: link, field: field, line: line, lineOffset: offset})
			}
			offset += len(source) + 1
		}
	}
	for _, field := range linkTargetFields {
		value := rec.Field(field)
		text, _ := value.Value.(string)
		link, ok := classifyInlineLink(text)
		if !ok {
			if ref, hasRef := value.AsRef(); hasRef && inlineRef.MatchString(ref.String()) {
				target := ref.String()
				link, ok = InlineLink{Label: target, Target: target, TargetRef: ref, Kind: "record"}, true
			}
		}
		if ok && !seen[link.Target] {
			seen[link.Target] = true
			if link.Target == strings.TrimSpace(text) {
				link.StartCol = len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
				link.EndCol = link.StartCol + len(link.Target)
			}
			links = append(links, recordLink{InlineLink: link, field: field})
		}
	}
	return links
}
