package values

import (
	"encoding/json"
	"strings"
)

// TurnDotsField holds the lazily hydrated TurnDot snapshots on a projected turn record.
const TurnDotsField = "turnDots"

// TurnPaneTitleField holds the resolved human title of a turn's pane on projected turn records.
const TurnPaneTitleField = "paneTitle"

// TurnTagsField holds the resolved human tag titles ([]string) attached to a projected turn record.
const TurnTagsField = "turnTags"

// TurnDot kind constants classify user-facing artifacts and subagent work per turn.
const (
	DotKindSubagent = "subagent"
	DotKindDocument = "document"
	DotKindPage     = "page"
	DotKindLink     = "link"
	DotKindFile     = "file"
	DotKindDecision = "decision"
	DotKindQA       = "qa"
)

// TurnDot is an immutable snapshot of one user-facing deliverable or subagent
// item attached to a turn. Plain data seam for UI projection and overlay lists.
type TurnDot struct {
	ID      string   `json:"id"`
	DotKind string   `json:"dotKind"`
	Icon    string   `json:"icon"`
	Tone    string   `json:"tone"`
	Label   string   `json:"label"`
	Title   string   `json:"title"`
	Preview string   `json:"preview,omitempty"`
	Target  string   `json:"target,omitempty"`
	Path    string   `json:"path,omitempty"`
	URL     string   `json:"url,omitempty"`
	Ref     Ref      `json:"ref"`
	Actions []string `json:"actions,omitempty"`
	Read    bool     `json:"read,omitempty"`
}

// ToMap serializes d into a pure JSON-safe Map.
func (d TurnDot) ToMap() Map {
	out := Map{
		"id":      d.ID,
		"dotKind": d.DotKind,
		"icon":    d.Icon,
		"tone":    d.Tone,
		"label":   d.Label,
		"title":   d.Title,
		"read":    d.Read,
	}
	if d.Preview != "" {
		out["preview"] = d.Preview
	}
	if d.Target != "" {
		out["target"] = d.Target
	}
	if d.Path != "" {
		out["path"] = d.Path
	}
	if d.URL != "" {
		out["url"] = d.URL
	}
	if !d.Ref.IsZero() {
		out["ref"] = Map{"kind": d.Ref.Kind, "id": d.Ref.ID}
	}
	if len(d.Actions) > 0 {
		out["actions"] = append([]string(nil), d.Actions...)
	}
	return out
}

// TurnDotFromMap decodes a TurnDot from a pure Map.
func TurnDotFromMap(m Map) TurnDot {
	args := Args(m)
	var ref Ref
	switch raw := m["ref"].(type) {
	case Ref:
		ref = raw
	case Map:
		rArgs := Args(raw)
		if k, id := rArgs.String("kind", ""), rArgs.String("id", ""); k != "" && id != "" {
			ref = Ref{Kind: k, ID: id}
		}
	case string:
		if parsed, ok := ParseRef(raw); ok {
			ref = parsed
		}
	}
	return TurnDot{
		ID:      args.String("id", ""),
		DotKind: args.String("dotKind", ""),
		Icon:    args.String("icon", ""),
		Tone:    args.String("tone", ""),
		Label:   args.String("label", ""),
		Title:   args.String("title", ""),
		Preview: args.String("preview", ""),
		Target:  args.String("target", ""),
		Path:    args.String("path", ""),
		URL:     args.String("url", ""),
		Ref:     ref,
		Actions: args.Strings("actions"),
		Read:    args.Bool("read", false),
	}
}

// RecordTurnDots decodes the TurnDot slice attached to a projected turn record.
func RecordTurnDots(rec Record) []TurnDot {
	raw, ok := rec.Raw()[TurnDotsField]
	if !ok || raw == nil {
		return nil
	}
	if dots, ok := raw.([]TurnDot); ok {
		return dots
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out []TurnDot
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

// RecordTurnTags decodes the resolved tag titles attached to a projected turn record.
func RecordTurnTags(rec Record) []string {
	raw, ok := rec.Raw()[TurnTagsField]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// DotToRecord projects a TurnDot as a first-class inspectable Record for list regions.
func DotToRecord(dot TurnDot) Record {
	title := strings.TrimSpace(dot.Title)
	if title == "" {
		title = dot.Label
	}
	if title == "" {
		title = dot.Target
	}
	if title == "" && !dot.Ref.IsZero() {
		title = dot.Ref.String()
	}
	fields := Map{
		"title":     title,
		"dotKind":   dot.DotKind,
		"icon":      dot.Icon,
		"tone":      dot.Tone,
		"label":     dot.Label,
		"preview":   dot.Preview,
		"target":    dot.Target,
		"path":      dot.Path,
		"url":       dot.URL,
		"targetRef": dot.Ref.String(),
		"actions":   dot.Actions,
		"hasUrl":    dot.URL != "",
		"hasPath":   dot.Path != "",
		"hasRef":    !dot.Ref.IsZero(),
		"read":      dot.Read,
	}
	id := dot.ID
	if id == "" {
		id = dot.Ref.String()
	}
	return NewRecord(Ref{Kind: "turn.dot", ID: id}, Schema{}, fields, nil, nil)
}
