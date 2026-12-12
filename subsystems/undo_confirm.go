package subsystems

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) undoScopeFor(screen values.Screen, args values.Args) values.UndoScope {
	scope := screen.UndoScope()
	if cs := args.Int64("changeSet", 0); cs > 0 {
		scope.ChangeSet = cs
		return scope
	}
	switch strings.ToLower(strings.TrimSpace(args.String("scope", ""))) {
	case "global":
		scope.Global = true
	case "screen":
		scope.Global = false
	default:
		scope.Global = !p.settings.Bool("records.scopedUndo", true)
	}
	return scope
}

func (p *Prototype) stepRecordsConfirmUndo(rs values.RunState, args values.Args) values.RunState {
	top := rs.Screen().Top()
	if top.Z() > 0 && top.Page().Route().View == "confirm_undo" {
		return rs
	}
	scope := p.undoScopeFor(rs.Screen(), args)
	preview, err := p.records.PreviewUndo(scope)
	if err != nil {
		return rs.Fail(err)
	}
	if preview.ChangeSet == 0 {
		return rs.WithValue("", preview).WithScreen(rs.Screen().Notify(values.Toast{
			Message: undoEmptyMessage(preview.SkippedSummary),
			Tone:    "info",
		}))
	}
	title := fmt.Sprintf("Undo #%d?", preview.ChangeSet)
	previewTitle := fmt.Sprintf("ChangeSet #%d · %s", preview.ChangeSet, undoRecordCountLabel(preview.RecordCount))
	route := values.Route{
		View: "confirm_undo",
		Params: values.Map{
			"title":        title,
			"previewTitle": previewTitle,
			"markdown":     renderUndoPreviewMarkdown(preview, time.Now()),
			"items":        undoConfirmChoices(preview),
		},
	}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	changeSet := preview.ChangeSet
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
		return region.WithSelection(func(state values.RunState, picked values.Record) values.RunState {
			state = state.WithScreen(state.Screen().Pop())
			verb := picked.Field("command").DisplayText()
			if verb == "" {
				return state
			}
			return state.Invoke(values.Command{
				Verb: verb,
				Args: values.Args{"changeSet": changeSet},
			})
		})
	})
	return rs.WithValue("", preview).WithScreen(rs.Screen().Push(page))
}

func undoEmptyMessage(skippedSummary string) string {
	if skippedSummary != "" {
		return "Nothing on this screen to undo (latest change is off-screen: " + skippedSummary + ")"
	}
	return "Nothing to undo"
}

func undoConfirmChoices(preview values.UndoPreview) values.RecordSet {
	desc := strings.TrimSpace(preview.Summary)
	if desc == "" {
		desc = fmt.Sprintf("Revert %d change(s)", len(preview.Changes))
	}
	rows := []values.Record{
		values.NewRecord(
			values.Ref{Kind: "choice", ID: "cancel"},
			values.Schema{},
			values.Map{
				"kind":        "choice",
				"id":          "cancel",
				"title":       "Cancel",
				"description": "Keep current values unchanged",
				"command":     "",
			},
			nil,
			nil,
		),
		values.NewRecord(
			values.Ref{Kind: "choice", ID: "confirm"},
			values.Schema{},
			values.Map{
				"kind":        "choice",
				"id":          "confirm",
				"title":       fmt.Sprintf("Undo #%d", preview.ChangeSet),
				"description": desc,
				"command":     "records.undo",
				"changeSet":   preview.ChangeSet,
			},
			nil,
			nil,
		),
	}
	return values.NewRecordSet(rows, nil)
}

func renderUndoPreviewMarkdown(preview values.UndoPreview, now time.Time) string {
	var b strings.Builder
	summary := strings.TrimSpace(preview.Summary)
	if summary == "" {
		summary = preview.Action
	}
	fmt.Fprintf(&b, "# Undo ChangeSet #%d — %s\n\n", preview.ChangeSet, summary)
	action := preview.Action
	if action == "" {
		action = "change"
	}
	meta := []string{
		"`" + action + "`",
		undoRecordCountLabel(preview.RecordCount),
	}
	if !preview.CreatedAt.IsZero() {
		meta = append(meta, formatUndoRelativeTime(preview.CreatedAt, now))
	}
	b.WriteString(strings.Join(meta, " · "))
	b.WriteString("\n\n")
	if len(preview.Changes) == 0 {
		b.WriteString("_No field changes recorded._\n")
		return b.String()
	}
	b.WriteString("| Record | Field | Current Value | Reset To |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	for _, ch := range preview.Changes {
		recordLabel := ch.Ref.String()
		if ch.RecordTitle != "" && ch.RecordTitle != recordLabel {
			recordLabel = fmt.Sprintf("%s (`%s`)", ch.RecordTitle, ch.Ref.String())
		}
		field := ch.Field
		if field == "" {
			field = ch.Op
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n",
			escapeMarkdownCell(recordLabel),
			escapeMarkdownCell(field),
			escapeMarkdownCell(ch.CurrentValue),
			escapeMarkdownCell(ch.ResetToValue),
		)
	}
	return b.String()
}

func undoRecordCountLabel(count int) string {
	if count == 1 {
		return "1 record"
	}
	return fmt.Sprintf("%d records", count)
}

func formatUndoRelativeTime(ts, now time.Time) string {
	d := now.Sub(ts)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return ts.UTC().Format("2006-01-02 15:04 UTC")
	}
}

func escapeMarkdownCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n", " ↵ ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return s
}
