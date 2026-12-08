package subsystems

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
)

type undoEntry struct {
	ref      values.Ref
	title    string
	toastMsg string
}

func (p *Prototype) stepUINotify(rs values.RunState, a values.Args) values.RunState {
	return rs.WithScreen(rs.Screen().NotifyAt(values.Toast{Message: a.String("text", ""), Tone: a.String("tone", "info")}, p.now()))
}

func (p *Prototype) now() time.Time {
	if p.clock != nil {
		return p.clock()
	}
	return time.Now()
}

func (p *Prototype) pushUndo(ref values.Ref, title, toastMsg string) {
	if ref.IsZero() {
		return
	}
	p.undoMu.Lock()
	defer p.undoMu.Unlock()
	p.undo = append(p.undo, undoEntry{ref: ref, title: title, toastMsg: toastMsg})
	if len(p.undo) > 50 {
		p.undo = p.undo[len(p.undo)-50:]
	}
}

func (p *Prototype) popUndo() (undoEntry, bool) {
	p.undoMu.Lock()
	defer p.undoMu.Unlock()
	if len(p.undo) == 0 {
		return undoEntry{}, false
	}
	last := p.undo[len(p.undo)-1]
	p.undo = p.undo[:len(p.undo)-1]
	return last, true
}

func archiveToastMessage(title string) string {
	return fmt.Sprintf("Archived %q · u to undo", title)
}

func (p *Prototype) stepRecordUndo(rs values.RunState, _ values.Args) values.RunState {
	entry, ok := p.popUndo()
	if !ok {
		return rs.WithScreen(rs.Screen().NotifyAt(values.Toast{Message: "Nothing to undo", Tone: "info"}, p.now()))
	}
	saved, err := p.records.Writer().Restore(entry.ref)
	if err != nil {
		return rs.Fail(err)
	}
	title := recordLabel(saved.Record(), entry.title, entry.ref)
	superseded := entry.toastMsg
	if superseded == "" {
		superseded = archiveToastMessage(title)
	}
	screen := saved.ApplyScreen(rs.Screen()).
		RefreshRecord(entry.ref, saved).
		DismissToastMessage(superseded).
		NotifyAt(values.Toast{Message: fmt.Sprintf("Restored %q", title), Tone: "success"}, p.now())
	return rs.WithValue("record", saved.Record()).WithScreen(screen)
}

func (t *TurnCoordinator) recordMutationFeedback(cmd values.Command, run values.ActionRun) {
	vals, steps := run.Values(), run.Steps()
	if archived, ok := t.archivedRecord(cmd, steps, vals); ok {
		title := recordLabel(archived, "", archived.Ref())
		msg := archiveToastMessage(title)
		t.proto.pushUndo(archived.Ref(), title, msg)
		t.screen = t.screen.NotifyAt(values.Toast{Message: msg, Tone: "info"}, t.proto.now())
		return
	}
	rec, ok := vals["$step.record"].(values.Record)
	if !ok || rec.Ref().IsZero() {
		return
	}
	title := recordLabel(rec, "", rec.Ref())
	notify := func(msg, tone string) {
		t.screen = t.screen.NotifyAt(values.Toast{Message: msg, Tone: tone}, t.proto.now())
	}
	switch {
	case cmd.Verb == "record.star" || cmd.Verb == "record.unstar" || hasRanStep(steps, "record.star") || (hasRanStep(steps, "record.prop.toggle") && cmd.Args.String("field", "") == "starStatus"):
		if rec.Field("starStatus").DisplayText() == "starred" {
			notify(fmt.Sprintf("Starred %q", title), "success")
		} else {
			notify(fmt.Sprintf("Unstarred %q", title), "info")
		}
	case cmd.Verb == "record.pin" || cmd.Verb == "record.unpin" || (hasRanStep(steps, "record.prop.toggle") && cmd.Args.String("field", "") == "pinStatus"):
		if rec.Field("pinStatus").DisplayText() == "pinned" {
			notify(fmt.Sprintf("Pinned %q", title), "success")
		} else {
			notify(fmt.Sprintf("Unpinned %q", title), "info")
		}
	case cmd.Verb == "record.set":
		notify(fmt.Sprintf("Saved %q", title), "success")
	}
}

func (t *TurnCoordinator) archivedRecord(cmd values.Command, steps []values.StepTrace, vals values.Map) (values.Record, bool) {
	for _, step := range steps {
		if step.Skipped {
			continue
		}
		if step.Verb == "record.archive" || (strings.HasSuffix(step.Verb, ".archive") && step.Verb != "outline.archive") {
			if rec, ok := vals["$step.record"].(values.Record); ok && !rec.Ref().IsZero() {
				return rec, true
			}
			if rec, ok := vals["$subject"].(values.Record); ok && !rec.Ref().IsZero() {
				return rec, true
			}
		}
		if step.Verb == "checklist.removeItem" {
			if rec, ok := vals["$subject"].(values.Record); ok && !rec.Ref().IsZero() {
				return rec, true
			}
			if ref, ok := cmd.Args.Ref("item"); ok {
				if rec, err := t.proto.reader.Load(ref); err == nil {
					return rec, true
				}
				return values.NewRecord(ref, values.Schema{Kind: ref.Kind}, nil, nil, nil), true
			}
		}
	}
	return values.Record{}, false
}

func hasRanStep(steps []values.StepTrace, verb string) bool {
	return slices.ContainsFunc(steps, func(s values.StepTrace) bool { return !s.Skipped && s.Verb == verb })
}

func recordLabel(rec values.Record, fallback string, ref values.Ref) string {
	if title := strings.TrimSpace(rec.Title()); title != "" {
		return title
	}
	if fallback != "" {
		return fallback
	}
	return ref.String()
}

func humanizeError(err error) string {
	if err == nil {
		return ""
	}
	return humanizeErrorString(err.Error())
}

func humanizeErrorString(raw string) string {
	msg := strings.TrimSpace(raw)
	for range 3 {
		prefix, rest, ok := strings.Cut(msg, ": ")
		if !ok || !isInternalPrefix(prefix) || strings.TrimSpace(rest) == "" {
			break
		}
		msg = strings.TrimSpace(rest)
	}
	switch {
	case strings.HasPrefix(msg, "no live capability or global step for "):
		return fmt.Sprintf("Command %s is not available here", strings.TrimPrefix(msg, "no live capability or global step for "))
	case strings.HasPrefix(msg, "recursive invocation of "):
		return "Blocked " + msg
	case msg == "no target ref or view":
		return "Nothing selected to open"
	case msg == "expected a target record ref":
		return "Select a valid record first"
	case msg == "missing from ref":
		return "Missing source record"
	}
	runes := []rune(msg)
	if len(runes) > 0 && unicode.IsLower(runes[0]) {
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	}
	return msg
}

func isInternalPrefix(prefix string) bool {
	if prefix == "" {
		return false
	}
	for i, r := range prefix {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && ((r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'))) {
			return false
		}
	}
	return true
}
