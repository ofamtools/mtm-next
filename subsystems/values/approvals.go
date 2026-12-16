package values

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ApprovalChoice is one selectable option on a ui.ask decision.
type ApprovalChoice struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// ApprovalItem is a pure, pre-resolved view model for an approval, decision,
// or signal item in the Approvals & Decisions queue (zero raw IDs in labels).
type ApprovalItem struct {
	Ref          Ref              `json:"ref"`
	Kind         string           `json:"kind"`     // "permission" | "decision" | "signal"
	Risk         string           `json:"risk"`     // "HIGH" | "MED" | "LOW" | "ASK" | "SIG"
	RiskTone     string           `json:"riskTone"` // "error" | "warning" | "success" | "info" | "accent"
	Tool         string           `json:"tool,omitempty"`
	Title        string           `json:"title"`
	Summary      string           `json:"summary,omitempty"`
	AlwaysRule   string           `json:"alwaysRule,omitempty"`
	PaneRef      Ref              `json:"paneRef,omitempty"`
	PaneTitle    string           `json:"paneTitle,omitempty"`
	TaskRef      Ref              `json:"taskRef,omitempty"`
	TaskTitle    string           `json:"taskTitle,omitempty"`
	LaneRef      Ref              `json:"laneRef,omitempty"`
	LaneTitle    string           `json:"laneTitle,omitempty"`
	ContextLabel string           `json:"contextLabel,omitempty"`
	StatusLabel  string           `json:"statusLabel"`
	StatusTone   string           `json:"statusTone"`
	Handled      bool             `json:"handled"`
	Verdict      string           `json:"verdict,omitempty"`
	VerdictTone  string           `json:"verdictTone,omitempty"`
	Answer       string           `json:"answer,omitempty"`
	Feedback     string           `json:"feedback,omitempty"`
	HandledAt    string           `json:"handledAt,omitempty"`
	PreviewKind  string           `json:"previewKind,omitempty"` // "diff" | "shell" | "json" | "ask" | "markdown"
	PreviewLines []string         `json:"previewLines,omitempty"`
	Choices      []ApprovalChoice `json:"choices,omitempty"`
}

// PresentApprovalItem resolves human labels, context titles, risk/status badges,
// choices, and preview lines for rec outside the UI renderer (zero raw IDs).
func PresentApprovalItem(rec Record) ApprovalItem {
	item := ApprovalItem{
		Ref:         rec.Ref(),
		Title:       approvalHumanTitle(rec),
		Tool:        strings.TrimSpace(rec.Field("tool").DisplayText()),
		AlwaysRule:  strings.TrimSpace(rec.Field("alwaysRule").DisplayText()),
		Feedback:    strings.TrimSpace(rec.Field("feedback").DisplayText()),
		Answer:      strings.TrimSpace(rec.Field("answer").DisplayText()),
		PreviewKind: strings.ToLower(strings.TrimSpace(rec.Field("previewKind").DisplayText())),
	}

	item.PaneRef, item.PaneTitle = resolveApprovalContextRef(rec, "pane")
	item.TaskRef, item.TaskTitle = resolveApprovalContextRef(rec, "task")
	item.LaneRef, item.LaneTitle = resolveApprovalContextRef(rec, "lane")
	item.ContextLabel = formatApprovalContext(rec, item)

	if rec.Kind() == "signal" {
		populateSignalApproval(rec, &item)
	} else {
		populateDecisionApproval(rec, &item)
	}
	return item
}

func approvalHumanTitle(rec Record) string {
	for _, key := range []string{"prompt", "title"} {
		if text := strings.TrimSpace(rec.Field(key).DisplayText()); text != "" {
			return text
		}
	}
	return rec.HumanTitle()
}

func resolveApprovalContextRef(rec Record, field string) (Ref, string) {
	ref, ok := rec.Field(field).AsRef()
	if !ok && rec.reader != nil {
		if linked, found := rec.Related(field).First(); found {
			return linked.Ref(), linked.HumanTitle()
		}
		return Ref{}, ""
	}
	if !ok || ref.IsZero() {
		return Ref{}, ""
	}
	if rec.reader != nil {
		if linked, err := rec.Resolve(ref); err == nil {
			return ref, linked.HumanTitle()
		}
	}
	return ref, HumanizeLabel(field)
}

func formatApprovalContext(rec Record, item ApprovalItem) string {
	var parts []string
	if item.PaneTitle != "" {
		parts = append(parts, item.PaneTitle)
	}
	if item.LaneTitle != "" {
		parts = append(parts, item.LaneTitle)
	}
	if item.TaskTitle != "" {
		parts = append(parts, item.TaskTitle)
	}
	if len(parts) == 0 && rec.Kind() == "signal" {
		if src := strings.TrimSpace(rec.Field("source").DisplayText()); src != "" {
			parts = append(parts, HumanizeLabel(src))
		}
		if author := strings.TrimSpace(rec.Field("author").DisplayText()); author != "" {
			parts = append(parts, author)
		}
		if container := strings.TrimSpace(rec.Field("container").DisplayText()); container != "" {
			parts = append(parts, container)
		}
	}
	if len(parts) == 0 {
		return "Workspace"
	}
	return strings.Join(parts, " · ")
}

// populateDecisionApproval presents a decision: a permission request when it
// names the tool or rule it asks about, else a plain ui.ask decision.
func populateDecisionApproval(rec Record, item *ApprovalItem) {
	item.Choices = ParseApprovalChoices(rec.Field("choices").Value)
	if item.Tool != "" || item.AlwaysRule != "" {
		item.Kind = "permission"
	} else {
		item.Kind = "decision"
	}
	if item.Tool == "" {
		if item.Kind == "decision" {
			item.Tool = "ui.ask"
		} else {
			item.Tool = "Permission"
		}
	}

	item.Risk, item.RiskTone = classifyApprovalRisk(rec, item.Kind)

	status := strings.ToLower(strings.TrimSpace(rec.Field("status").DisplayText()))
	if status == "" {
		status = "open"
	}
	item.HandledAt = strings.TrimSpace(rec.Field("answeredAt").DisplayText())
	verdict := strings.ToLower(strings.TrimSpace(rec.Field("verdict").DisplayText()))

	switch status {
	case "answered":
		item.Handled = true
		item.StatusLabel = "Answered"
		item.StatusTone = "success"
		item.Verdict, item.VerdictTone = formatApprovalVerdict(verdict, item.Answer, "✓ ANSWERED", "success")
	case "dismissed":
		item.Handled = true
		item.StatusLabel = "Dismissed"
		item.StatusTone = "error"
		item.Verdict, item.VerdictTone = formatApprovalVerdict(verdict, item.Answer, "✕ DENIED", "error")
	default:
		item.Handled = false
		item.StatusLabel = "Waiting"
		item.StatusTone = "warning"
	}

	details := strings.TrimSpace(rec.Field("details").DisplayText())
	preview := extractPreviewLines(rec.Field("preview").Value)
	if len(preview) == 0 && details != "" {
		preview = strings.Split(details, "\n")
	} else if details != "" {
		item.Summary = details
	}
	item.PreviewLines = preview
	if item.PreviewKind == "" {
		item.PreviewKind = detectPreviewKind(item.Kind, item.PreviewLines)
	}
}

func populateSignalApproval(rec Record, item *ApprovalItem) {
	item.Kind = "signal"
	src := strings.TrimSpace(rec.Field("source").DisplayText())
	eventKind := strings.TrimSpace(rec.Field("eventKind").DisplayText())
	switch {
	case src != "" && eventKind != "":
		item.Tool = HumanizeLabel(src) + " · " + HumanizeLabel(eventKind)
	case src != "":
		item.Tool = HumanizeLabel(src)
	case eventKind != "":
		item.Tool = HumanizeLabel(eventKind)
	default:
		item.Tool = "Signal"
	}

	item.Risk, item.RiskTone = classifyApprovalRisk(rec, item.Kind)
	state := strings.ToLower(strings.TrimSpace(rec.Field("triageState").DisplayText()))
	if state == "" {
		state = "unreviewed"
	}
	item.HandledAt = strings.TrimSpace(rec.Field("handledAt").DisplayText())
	if item.HandledAt == "" {
		item.HandledAt = strings.TrimSpace(rec.Field("occurredAt").DisplayText())
	}
	verdict := strings.ToLower(strings.TrimSpace(rec.Field("verdict").DisplayText()))

	switch state {
	case "done":
		item.Handled = true
		item.StatusLabel = "Done"
		item.StatusTone = "success"
		item.Verdict, item.VerdictTone = formatApprovalVerdict(verdict, "", "✓ DONE", "success")
	case "noise":
		item.Handled = true
		item.StatusLabel = "Dismissed"
		item.StatusTone = "muted"
		item.Verdict, item.VerdictTone = formatApprovalVerdict(verdict, "", "✕ DISMISSED", "muted")
	case "actionable":
		item.Handled = false
		item.StatusLabel = "Actionable"
		item.StatusTone = "accent"
	default:
		item.Handled = false
		item.StatusLabel = "Unreviewed"
		item.StatusTone = "warning"
	}

	body := strings.TrimSpace(rec.Field("body").DisplayText())
	if body != "" {
		item.PreviewLines = strings.Split(body, "\n")
	}
	if url := strings.TrimSpace(rec.Field("url").DisplayText()); url != "" {
		item.Summary = url
	}
	if item.PreviewKind == "" {
		item.PreviewKind = detectPreviewKind(item.Kind, item.PreviewLines)
	}
}

func classifyApprovalRisk(rec Record, kind string) (string, string) {
	raw := strings.ToUpper(strings.TrimSpace(rec.Field("risk").DisplayText()))
	switch raw {
	case "HIGH", "CRITICAL", "ERROR":
		return "HIGH", "error"
	case "MED", "MEDIUM", "WARN", "WARNING":
		return "MED", "warning"
	case "LOW":
		return "LOW", "success"
	case "ASK":
		return "ASK", "info"
	}
	if kind == "signal" {
		ev := strings.ToLower(strings.TrimSpace(rec.Field("eventKind").DisplayText()))
		if strings.Contains(ev, "fail") || strings.Contains(ev, "alert") || strings.Contains(ev, "error") {
			return "HIGH", "error"
		}
		if strings.Contains(ev, "review") || strings.Contains(ev, "approval") {
			return "MED", "warning"
		}
		return "SIG", "info"
	}
	if kind == "decision" {
		return "ASK", "info"
	}
	tool := strings.ToLower(strings.TrimSpace(rec.Field("tool").DisplayText()))
	if tool == "bash" || strings.Contains(tool, "exec") || strings.Contains(tool, "delete") {
		return "HIGH", "error"
	}
	if tool == "edit" || tool == "write" {
		return "MED", "warning"
	}
	return "LOW", "success"
}

func formatApprovalVerdict(verdict, answer, fallbackBadge, fallbackTone string) (string, string) {
	switch verdict {
	case "allowed", "allow_once":
		return "✓ ALLOWED", "success"
	case "allowed_always", "allow_always":
		return "✓ ALWAYS", "success"
	case "denied", "deny":
		return "✕ DENIED", "error"
	case "feedback":
		return "✓ FEEDBACK", "info"
	case "chosen":
		return "✓ CHOSEN", "success"
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "allow_once":
		return "✓ ALLOWED", "success"
	case "allow_always":
		return "✓ ALWAYS", "success"
	case "deny":
		return "✕ DENIED", "error"
	}
	return fallbackBadge, fallbackTone
}

func extractPreviewLines(raw any) []string {
	switch v := raw.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return strings.Split(v, "\n")
	case []string:
		return append([]string(nil), v...)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, fmt.Sprint(item))
		}
		return out
	}
	return nil
}

func detectPreviewKind(kind string, lines []string) string {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "diff --git ") || strings.HasPrefix(trimmed, "@@ ") || strings.HasPrefix(trimmed, "--- a/") {
			return "diff"
		}
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			return "json"
		}
		if strings.HasPrefix(trimmed, "$ ") || strings.HasPrefix(trimmed, "# Proposed command") {
			return "shell"
		}
		break
	}
	if kind == "decision" {
		return "ask"
	}
	return "markdown"
}

// ParseApprovalChoices decodes choices stored as strings, maps, or JSON text.
func ParseApprovalChoices(raw any) []ApprovalChoice {
	if raw == nil {
		return nil
	}
	if text, ok := raw.(string); ok {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return nil
		}
		var decoded any
		if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
			raw = decoded
		} else {
			return []ApprovalChoice{{ID: trimmed, Label: trimmed}}
		}
	}
	switch v := raw.(type) {
	case []string:
		out := make([]ApprovalChoice, 0, len(v))
		for _, s := range v {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out = append(out, ApprovalChoice{ID: trimmed, Label: trimmed})
			}
		}
		return out
	case []Map:
		out := make([]ApprovalChoice, 0, len(v))
		for i, m := range v {
			out = append(out, choiceFromMap(m, i))
		}
		return out
	case []any:
		out := make([]ApprovalChoice, 0, len(v))
		for i, item := range v {
			switch elem := item.(type) {
			case string:
				if trimmed := strings.TrimSpace(elem); trimmed != "" {
					out = append(out, ApprovalChoice{ID: trimmed, Label: trimmed})
				}
			case Map:
				out = append(out, choiceFromMap(elem, i))
			}
		}
		return out
	}
	return nil
}

func choiceFromMap(m Map, index int) ApprovalChoice {
	args := Args(m)
	id := strings.TrimSpace(args.String("id", ""))
	label := strings.TrimSpace(args.String("label", ""))
	if label == "" {
		label = strings.TrimSpace(args.String("title", ""))
	}
	if label == "" {
		label = id
	}
	if id == "" {
		id = label
	}
	if id == "" {
		id = fmt.Sprintf("option-%d", index+1)
		label = fmt.Sprintf("Option %d", index+1)
	}
	return ApprovalChoice{
		ID:          id,
		Label:       label,
		Description: strings.TrimSpace(args.String("description", "")),
	}
}
