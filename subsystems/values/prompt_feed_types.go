package values

import (
	"encoding/json"
	"strings"
)

// TurnDotsField holds the lazily hydrated TurnDot snapshots on a projected turn record.
const TurnDotsField = "turnDots"

// TurnPaneTitleField holds the resolved human title of a turn's pane on projected turn records.
const TurnPaneTitleField = "paneTitle"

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
	Target  string   `json:"target,omitempty"`
	Path    string   `json:"path,omitempty"`
	URL     string   `json:"url,omitempty"`
	Ref     Ref      `json:"ref"`
	Actions []string `json:"actions,omitempty"`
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
		"target":    dot.Target,
		"path":      dot.Path,
		"url":       dot.URL,
		"targetRef": dot.Ref.String(),
		"actions":   dot.Actions,
		"hasUrl":    dot.URL != "",
		"hasPath":   dot.Path != "",
		"hasRef":    !dot.Ref.IsZero(),
	}
	id := dot.ID
	if id == "" {
		id = dot.Ref.String()
	}
	return NewRecord(Ref{Kind: "turn.dot", ID: id}, Schema{}, fields, nil, nil)
}
