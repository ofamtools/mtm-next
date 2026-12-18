package webproto

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
)

var layerTitles = map[string]string{
	"L0": "L0 — Shell",
	"L1": "L1 — Surfaces",
	"L2": "L2 — Regions & Bars",
	"L3": "L3 — Components",
	"L4": "L4 — Controls & Actions",
}

func renderLayeredMapMarkdown(snap SpecSnapshot) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Screen & Component Map\n\n")
	fmt.Fprintf(&b, "- **Spec Version:** `v%d`\n", snap.Version)
	fmt.Fprintf(&b, "- **Updated:** `%s`\n", snap.UpdatedAt)
	fmt.Fprintf(&b, "- **Total Components:** `%d`\n\n", len(snap.Elements))

	byLayer := make(map[string][]ElementSpec, len(validLayers))
	for _, el := range snap.Elements {
		byLayer[el.Layer] = append(byLayer[el.Layer], el)
	}

	b.WriteString("## Layer Summary\n\n")
	b.WriteString("| Layer | Components |\n")
	b.WriteString("| --- | --- |\n")
	for _, layer := range validLayers {
		fmt.Fprintf(&b, "| %s | %d |\n", layerTitles[layer], len(byLayer[layer]))
	}
	b.WriteString("\n")

	for _, layer := range validLayers {
		items := byLayer[layer]
		fmt.Fprintf(&b, "## %s\n\n", layerTitles[layer])
		if len(items) == 0 {
			b.WriteString("_No components in this layer._\n\n")
			continue
		}
		for _, el := range items {
			fmt.Fprintf(&b, "### %s (`%s`)\n\n", el.Label, el.ID)
			parent := el.ParentID
			if parent == "" {
				parent = "(root)"
			}
			fmt.Fprintf(&b, "- **Kind:** `%s` | **Parent:** `%s`\n", el.Kind, parent)
			if el.Description != "" {
				fmt.Fprintf(&b, "- **Description:** %s\n", el.Description)
			}
			writePropertiesMarkdown(&b, el.Properties, el.PropTypes)
			writeActionsMarkdown(&b, el.Behaviors)
			b.WriteString("\n")
		}
	}

	return b.String()
}

func writePropertiesMarkdown(b *strings.Builder, props map[string]any, propTypes map[string]string) {
	keysMap := make(map[string]struct{}, len(props)+len(propTypes))
	for k := range props {
		keysMap[k] = struct{}{}
	}
	for k := range propTypes {
		keysMap[k] = struct{}{}
	}
	if len(keysMap) == 0 {
		b.WriteString("\n**Properties:** _none_\n")
		return
	}
	keys := make([]string, 0, len(keysMap))
	for k := range keysMap {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	b.WriteString("\n**Properties**\n\n")
	b.WriteString("| Property | Type |\n")
	b.WriteString("| --- | --- |\n")
	for _, k := range keys {
		val := props[k]
		propType := inferPropertyType(val, propTypes[k])
		fmt.Fprintf(b, "| `%s` | `%s` |\n", k, propType)
	}
}

func writeActionsMarkdown(b *strings.Builder, behaviors []BehaviorSpec) {
	if len(behaviors) == 0 {
		b.WriteString("\n**Actions:** _none_\n")
		return
	}
	b.WriteString("\n**Actions**\n\n")
	for _, beh := range behaviors {
		name := actionDisplayLabel(beh)
		trig := strings.TrimSpace(beh.Trigger)
		if trig != "" {
			fmt.Fprintf(b, "- **%s** (`%s`)\n", name, trig)
		} else {
			fmt.Fprintf(b, "- **%s**\n", name)
		}
	}
}

func inferPropertyType(val any, explicit string) string {
	if t := strings.TrimSpace(explicit); t != "" {
		return t
	}
	switch v := val.(type) {
	case nil:
		return "any"
	case bool:
		return "bool"
	case int, int32, int64:
		return "int"
	case float64:
		if math.Trunc(v) == v {
			return "int"
		}
		return "number"
	case string:
		return "string"
	case []string:
		return "string[]"
	case []any:
		if len(v) == 0 {
			return "list"
		}
		allStrings := true
		for _, item := range v {
			if _, ok := item.(string); !ok {
				allStrings = false
				break
			}
		}
		if allStrings {
			return "string[]"
		}
		return "list"
	case map[string]any:
		return "object"
	default:
		return "any"
	}
}

func actionDisplayLabel(beh BehaviorSpec) string {
	if label := strings.TrimSpace(beh.Label); label != "" {
		return label
	}
	if id := strings.TrimSpace(beh.ID); id != "" {
		return humanizeActionID(id)
	}
	if trig := strings.TrimSpace(beh.Trigger); trig != "" {
		return titleWords(trig)
	}
	return "Action"
}

func humanizeActionID(id string) string {
	parts := strings.Split(id, ".")
	if len(parts) > 1 {
		parts = parts[1:]
	}
	var words []string
	for _, part := range parts {
		words = append(words, splitIdentifierWords(part)...)
	}
	if len(words) == 0 {
		return "Action"
	}
	return strings.Join(words, " ")
}

func splitIdentifierWords(raw string) []string {
	cleaned := strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSpace(raw))
	var out []string
	for _, token := range strings.Fields(cleaned) {
		var cur []rune
		runes := []rune(token)
		for i, r := range runes {
			if i > 0 && unicode.IsUpper(r) {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextLower) {
					out = append(out, formatWord(string(cur)))
					cur = cur[:0]
				}
			}
			cur = append(cur, r)
		}
		if len(cur) > 0 {
			out = append(out, formatWord(string(cur)))
		}
	}
	return out
}

func titleWords(raw string) string {
	words := splitIdentifierWords(raw)
	if len(words) == 0 {
		return "Action"
	}
	return strings.Join(words, " ")
}

func formatWord(w string) string {
	upper := strings.ToUpper(w)
	switch upper {
	case "AI", "UI", "ID", "URL", "API":
		return upper
	}
	runes := []rune(strings.ToLower(w))
	if len(runes) == 0 {
		return ""
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
