package records

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// PreviewUndo selects the undoable change set matching scope and builds a live
// before/after diff preview of every affected field, record, and relation.
func (e *engine) PreviewUndo(scope values.UndoScope) (values.UndoPreview, error) {
	target, skipped, err := e.findScopedUndoTarget(scope)
	if err != nil {
		return values.UndoPreview{}, err
	}
	if target == nil {
		return values.UndoPreview{SkippedSummary: skipped}, nil
	}
	return values.UndoPreview{
		ChangeSet:   target.Number,
		Action:      target.Action,
		Summary:     target.Summary,
		CreatedAt:   target.CreatedAt,
		RecordCount: len(undoTargetRefs(*target)),
		Changes:     e.buildUndoFieldDiffs(*target),
	}, nil
}

// UndoScoped executes the undoable change set matching scope (or a pinned
// ChangeSet #N) via UndoChangeSet and invalidates caches identically to Undo.
func (e *engine) UndoScoped(scope values.UndoScope) (values.ChangeResult, error) {
	target, _, err := e.findScopedUndoTarget(scope)
	if err != nil {
		return values.ChangeResult{}, err
	}
	if target == nil {
		return values.ChangeResult{}, nil
	}
	change, err := e.store.UndoChangeSet(target.Number, e.actor)
	if errors.Is(err, data.ErrNotFound) {
		return values.ChangeResult{}, nil
	}
	if err != nil {
		return values.ChangeResult{}, fmt.Errorf("records: undo: %w", err)
	}
	return e.finishUndo(change)
}

func (e *engine) finishUndo(change *data.ChangeSet) (values.ChangeResult, error) {
	if change == nil {
		return values.ChangeResult{}, nil
	}
	e.recordOwnWrite(change)
	target, err := e.store.ChangeSet(change.UndoOf)
	if err != nil {
		e.entities.Clear()
		e.deps.InvalidateAll()
		return values.ChangeResult{}, fmt.Errorf("records: undone change: %w", err)
	}
	refSet := make(map[values.Ref]struct{})
	kindSet := make(map[string]struct{})
	relSet := make(map[values.DepKey]struct{})
	collectChangeSetEffects(*change, refSet, kindSet, relSet)
	collectChangeSetEffects(*target, refSet, kindSet, relSet)
	for ref := range refSet {
		e.entities.Delete(ref)
	}
	changedRefs, changedKinds, changedRels := sortedDeltaSlices(refSet, kindSet, relSet)
	e.invalidateWithDerived(changedRefs, changedKinds, changedRels)
	var refs []values.Ref
	for _, affected := range target.Targets() {
		refs = append(refs, valueRef(affected.Ref))
	}
	return values.NewChangeResult(target.Summary, refs, change.Number), nil
}

func (e *engine) findScopedUndoTarget(scope values.UndoScope) (*data.ChangeSet, string, error) {
	if scope.ChangeSet > 0 {
		target, err := e.store.ValidateUndoChangeSet(scope.ChangeSet)
		if errors.Is(err, data.ErrNotFound) {
			return nil, "", nil
		}
		if err != nil {
			return nil, "", err
		}
		return target, "", nil
	}
	state, err := e.store.ActorUndoState(e.actor)
	if err != nil {
		return nil, "", fmt.Errorf("records: undo history: %w", err)
	}
	var skippedSummary string
	for _, cs := range state.History {
		if cs.Action == "undo" || cs.Action == "redo" || state.Undone[cs.Number] > 0 {
			continue
		}
		if scope.Global {
			target, err := e.store.ValidateUndoChangeSet(cs.Number)
			if err != nil {
				continue
			}
			return target, "", nil
		}
		targets := undoTargetRefs(cs)
		if len(targets) == 0 {
			continue
		}
		if !matchesUndoScope(cs, targets, scope) {
			if skippedSummary == "" {
				skippedSummary = changeSetDisplaySummary(cs)
			}
			continue
		}
		target, err := e.store.ValidateUndoChangeSet(cs.Number)
		if err != nil {
			if skippedSummary == "" {
				skippedSummary = changeSetDisplaySummary(cs)
			}
			continue
		}
		return target, "", nil
	}
	return nil, skippedSummary, nil
}

func undoTargetRefs(cs data.ChangeSet) []values.Ref {
	raw := cs.Targets()
	out := make([]values.Ref, 0, len(raw))
	for _, t := range raw {
		if t.Ref == data.WorkspaceRef || t.Ref.Kind == "" || t.Ref.ID == "" {
			continue
		}
		out = append(out, valueRef(t.Ref))
	}
	return out
}

func matchesUndoScope(cs data.ChangeSet, targets []values.Ref, scope values.UndoScope) bool {
	// What the change made itself (an attachment, its tags) goes with it, as
	// long as something it touched is on screen.
	targets = withoutCreated(cs, targets, scope)
	if len(targets) == 0 {
		return false
	}
	if len(scope.Kinds) == 0 {
		// Single-record / non-collection screen: every target must be on screen.
		for _, ref := range targets {
			if !scope.Refs[ref] {
				return false
			}
		}
		return true
	}
	// Collection/index screen: every target's kind must belong to the active
	// collection kinds (or the target itself must be directly shown on screen).
	for _, ref := range targets {
		if !scope.Kinds[ref.Kind] && !scope.Refs[ref] {
			return false
		}
	}
	if len(targets) == 1 {
		return true
	}
	// Multi-record batch: allow only when every target is currently visible on
	// screen OR every non-bookkeeping change is archive/unarchive/delete on the
	// active collection kinds.
	allVisible := true
	for _, ref := range targets {
		if !scope.Refs[ref] {
			allVisible = false
			break
		}
	}
	if allVisible {
		return true
	}
	allKinds := true
	for _, ref := range targets {
		if !scope.Kinds[ref.Kind] {
			allKinds = false
			break
		}
	}
	return allKinds && isArchiveOrDeleteChangeSet(cs)
}

// withoutCreated leaves out the records cs made that are not on screen, unless
// it did nothing else.
func withoutCreated(cs data.ChangeSet, targets []values.Ref, scope values.UndoScope) []values.Ref {
	created := map[values.Ref]bool{}
	for _, ch := range cs.Changes {
		if ch.Op == data.OpCreate {
			created[valueRef(ch.Ref)] = true
		}
	}
	rest := slices.DeleteFunc(slices.Clone(targets), func(ref values.Ref) bool { return created[ref] && !scope.Refs[ref] })
	if len(rest) == 0 {
		return targets
	}
	return rest
}

func isArchiveOrDeleteChangeSet(cs data.ChangeSet) bool {
	hasActionable := false
	for _, ch := range cs.Changes {
		if ch.Op == data.OpField && isUndoBookkeepingField(ch.Field) {
			continue
		}
		hasActionable = true
		if ch.Op == data.OpDelete {
			continue
		}
		if ch.Op == data.OpStatus && ch.Field == data.ColArchiveStatus {
			continue
		}
		return false
	}
	return hasActionable
}

func isUndoBookkeepingField(field string) bool {
	switch field {
	case "readAt", "viewedAt", "promptedAt":
		return true
	}
	return false
}

func changeSetDisplaySummary(cs data.ChangeSet) string {
	if summary := strings.TrimSpace(cs.Summary); summary != "" {
		return summary
	}
	if cs.Action != "" {
		return fmt.Sprintf("#%d (%s)", cs.Number, cs.Action)
	}
	return fmt.Sprintf("#%d", cs.Number)
}

func (e *engine) buildUndoFieldDiffs(cs data.ChangeSet) []values.UndoFieldDiff {
	proj := e.projector()
	liveCache := make(map[core.Ref]*data.Record)
	liveLoaded := make(map[core.Ref]bool)
	relCache := make(map[core.Ref][]data.Relation)

	loadLive := func(ref core.Ref) *data.Record {
		if !liveLoaded[ref] {
			liveLoaded[ref] = true
			if rec, err := e.store.GetCurrent(ref); err == nil {
				liveCache[ref] = rec
			}
		}
		return liveCache[ref]
	}
	titleFor := func(ref core.Ref, fallbackRaw any) string {
		if rec := loadLive(ref); rec != nil {
			if title := proj.record(*rec).Title(); title != "" {
				return title
			}
		}
		if rec, ok := decodeLoggedRecord(fallbackRaw); ok {
			if title := proj.record(rec).Title(); title != "" {
				return title
			}
		}
		return data.RefText(ref)
	}
	hasLiveRel := func(rel data.Relation) bool {
		rels, ok := relCache[rel.From]
		if !ok {
			batch, err := e.store.RelationsBatch([]core.Ref{rel.From})
			if err == nil {
				rels = batch[rel.From]
			}
			relCache[rel.From] = rels
		}
		for _, r := range rels {
			if r.From == rel.From && r.Kind == rel.Kind && r.To == rel.To {
				return true
			}
		}
		return false
	}

	diffs := make([]values.UndoFieldDiff, 0, len(cs.Changes))
	for _, ch := range cs.Changes {
		switch ch.Op {
		case data.OpCreate:
			current := "(deleted)"
			if loadLive(ch.Ref) != nil {
				current = "(exists)"
			}
			diffs = append(diffs, values.UndoFieldDiff{
				Ref:          valueRef(ch.Ref),
				RecordTitle:  titleFor(ch.Ref, ch.New),
				Op:           "create",
				Field:        "(record)",
				CurrentValue: current,
				ResetToValue: "(delete record)",
			})
		case data.OpDelete:
			current := "(deleted)"
			if loadLive(ch.Ref) != nil {
				current = "(exists)"
			}
			diffs = append(diffs, values.UndoFieldDiff{
				Ref:          valueRef(ch.Ref),
				RecordTitle:  titleFor(ch.Ref, ch.Old),
				Op:           "delete",
				Field:        "(record)",
				CurrentValue: current,
				ResetToValue: "(restore record)",
			})
		case data.OpField, data.OpLocal, data.OpStatus:
			rec := loadLive(ch.Ref)
			current := "(deleted)"
			if rec != nil {
				current = liveChangeFieldValue(*rec, ch)
			}
			resetTo := "(unset)"
			if ch.HadOld && ch.Old != nil {
				resetTo = formatUndoValue(ch.Old)
			}
			diffs = append(diffs, values.UndoFieldDiff{
				Ref:          valueRef(ch.Ref),
				RecordTitle:  titleFor(ch.Ref, nil),
				Op:           "patch",
				Field:        ch.Field,
				CurrentValue: current,
				ResetToValue: resetTo,
			})
		case data.OpRelate, data.OpUnrelate:
			raw := ch.New
			if ch.Op == data.OpUnrelate || raw == nil {
				raw = ch.Old
			}
			rel, ok := decodeLoggedRelation(raw)
			subject := ch.Ref
			linkText := data.RefText(ch.Ref)
			field := "relation"
			current := "(unlinked)"
			if ok {
				subject = rel.From
				if subject == data.WorkspaceRef && rel.To.Kind != "" {
					subject = rel.To
				}
				field = rel.Kind
				linkText = fmt.Sprintf("%s -[%s]-> %s", data.RefText(rel.From), rel.Kind, data.RefText(rel.To))
				if hasLiveRel(rel) {
					current = linkText
				}
			}
			resetTo := fmt.Sprintf("(unlink %s)", linkText)
			if ch.Op == data.OpUnrelate {
				resetTo = fmt.Sprintf("(re-link %s)", linkText)
			}
			diffs = append(diffs, values.UndoFieldDiff{
				Ref:          valueRef(subject),
				RecordTitle:  titleFor(subject, nil),
				Op:           ch.Op,
				Field:        field,
				CurrentValue: current,
				ResetToValue: resetTo,
			})
		}
	}
	return diffs
}

func liveChangeFieldValue(rec data.Record, ch data.FieldChange) string {
	if ch.Op == data.OpStatus {
		switch ch.Field {
		case data.ColArchiveStatus:
			return formatUndoValue(rec.ArchiveStatus)
		case data.ColStarStatus:
			return formatUndoValue(rec.StarStatus)
		case data.ColSnoozedUntil:
			if rec.SnoozedUntil == nil {
				return "(unset)"
			}
			return rec.SnoozedUntil.UTC().Format(data.TimeFormat)
		}
	}
	if v, ok := rec.Value(ch.Field); ok && v != nil {
		return formatUndoValue(v)
	}
	if ch.HasNew && ch.New != nil {
		// Record exists without this field now (cleared or unset).
		return "(unset)"
	}
	return "(unset)"
}

func formatUndoValue(v any) string {
	if v == nil {
		return "(unset)"
	}
	text := data.Text(v)
	if text == "" {
		return "(unset)"
	}
	return text
}

func decodeLoggedRecord(raw any) (data.Record, bool) {
	if raw == nil {
		return data.Record{}, false
	}
	if rec, ok := raw.(data.Record); ok {
		return rec, rec.Kind != "" && rec.ID != ""
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return data.Record{}, false
	}
	var rec data.Record
	if err := json.Unmarshal(encoded, &rec); err != nil {
		return data.Record{}, false
	}
	return rec, rec.Kind != "" && rec.ID != ""
}
