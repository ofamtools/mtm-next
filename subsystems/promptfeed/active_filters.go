package promptfeed

import (
	"cmp"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	harnessKind    = "harness"
	turnStatusKind = "turn.status"
)

// ActiveRootTasks returns distinct non-archived root tasks that have at least one
// non-archived turn (directly or via their pane, or via any descendant subtask),
// sorted alphabetically by title and cached per store rev.
func (s *Service) ActiveRootTasks() ([]values.Record, error) {
	if s == nil || s.reader == nil {
		return nil, nil
	}
	rev, cacheable, paneTitles := s.cacheState()
	if cacheable {
		if cached, hit := s.cachedFilterList(rev, "rootTasks"); hit {
			return cached, nil
		}
	}

	all, err := s.reader.Query(values.QuerySpec{Kind: turnKind})
	if err != nil {
		return nil, err
	}

	paneIDs := map[string]bool{}
	rawTaskIDs := map[string]string{}
	activeTurns := make([]values.Record, 0, len(all.Items()))
	for _, rec := range all.Items() {
		if strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
			continue
		}
		activeTurns = append(activeTurns, rec)
		if tRef := recordTaskRef(rec); !tRef.IsZero() && strings.TrimSpace(tRef.ID) != "" {
			id := strings.TrimSpace(tRef.ID)
			rawTaskIDs[strings.ToLower(id)] = id
		}
		if pRef := turnPaneRef(rec); !pRef.IsZero() && strings.TrimSpace(pRef.ID) != "" {
			paneIDs[strings.TrimSpace(pRef.ID)] = true
		}
	}

	if len(paneIDs) > 10 {
		paneTitles.ensureAllLoaded(s.reader)
	} else {
		for pid := range paneIDs {
			paneTitles.ensureLoaded(s.reader, values.Ref{Kind: paneKind, ID: pid})
		}
	}
	for _, rec := range activeTurns {
		if pRef := turnPaneRef(rec); !pRef.IsZero() {
			if pt := strings.TrimSpace(paneTitles.taskIDOf(pRef.ID)); pt != "" {
				rawTaskIDs[strings.ToLower(pt)] = pt
			}
		}
	}

	rootIDs := map[string]string{}
	for _, tid := range rawTaskIDs {
		if rootID := paneTitles.resolveRootTaskID(s.reader, tid); rootID != "" {
			rootIDs[strings.ToLower(rootID)] = rootID
		}
	}

	out := make([]values.Record, 0, len(rootIDs))
	for _, rootID := range rootIDs {
		rootRec, lerr := s.reader.Load(values.Ref{Kind: taskKind, ID: rootID})
		if lerr != nil || rootRec.Ref().IsZero() || strings.EqualFold(fieldText(rootRec, "archiveStatus"), "archived") {
			continue
		}
		title := firstNonEmpty(fieldText(rootRec, "title"), rootRec.HumanTitle(), rootID)
		out = append(out, values.NewRecord(
			values.Ref{Kind: taskKind, ID: rootID},
			values.Schema{Kind: taskKind},
			values.Map{"id": rootID, "title": title},
			nil,
			nil,
		))
	}

	sortRecordsByTitle(out)
	if cacheable {
		s.putFilterList(rev, "rootTasks", out)
	}
	return out, nil
}

// ActiveTags returns non-archived tags that are related to at least one turn or pane,
// sorted alphabetically by title and cached per store rev.
func (s *Service) ActiveTags() ([]values.Record, error) {
	if s == nil || s.reader == nil {
		return nil, nil
	}
	rev, cacheable, _ := s.cacheState()
	if cacheable {
		if cached, hit := s.cachedFilterList(rev, "tags"); hit {
			return cached, nil
		}
	}

	tagSet, err := s.reader.Query(values.QuerySpec{Kind: tagKind})
	if err != nil {
		return nil, err
	}

	relReader, hasEdges := s.reader.(relationEdgeReader)
	out := make([]values.Record, 0, len(tagSet.Items()))
	for _, tag := range tagSet.Items() {
		ref := tag.Ref()
		if ref.IsZero() || strings.EqualFold(fieldText(tag, "archiveStatus"), "archived") {
			continue
		}
		if !s.tagHasTurnOrPane(relReader, hasEdges, ref) {
			continue
		}
		title := firstNonEmpty(fieldText(tag, "title"), fieldText(tag, "name"), fieldText(tag, "slug"), ref.ID)
		out = append(out, values.NewRecord(
			values.Ref{Kind: tagKind, ID: ref.ID},
			values.Schema{Kind: tagKind},
			values.Map{"id": ref.ID, "title": title},
			nil,
			nil,
		))
	}

	sortRecordsByTitle(out)
	if cacheable {
		s.putFilterList(rev, "tags", out)
	}
	return out, nil
}

func (s *Service) tagHasTurnOrPane(relReader relationEdgeReader, hasEdges bool, tagRef values.Ref) bool {
	if hasEdges {
		edges, err := relReader.Relations(tagRef)
		if err == nil {
			for _, edge := range edges {
				if edge.Target.ID != "" && (edge.Target.Kind == turnKind || edge.Target.Kind == paneKind) {
					return true
				}
			}
			return false
		}
	}
	if turns, err := s.reader.Related(tagRef, turnKind); err == nil && len(turns) > 0 {
		return true
	}
	if panes, err := s.reader.Related(tagRef, paneKind); err == nil && len(panes) > 0 {
		return true
	}
	return false
}

// ActiveHarnesses returns distinct harnesses present on non-archived turns, resolved
// to their display titles and sorted alphabetically, cached per store rev.
func (s *Service) ActiveHarnesses() ([]values.Record, error) {
	if s == nil || s.reader == nil {
		return nil, nil
	}
	rev, cacheable, _ := s.cacheState()
	if cacheable {
		if cached, hit := s.cachedFilterList(rev, "harnesses"); hit {
			return cached, nil
		}
	}

	all, err := s.reader.Query(values.QuerySpec{Kind: turnKind})
	if err != nil {
		return nil, err
	}

	seen := map[string]string{}
	for _, rec := range all.Items() {
		if strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
			continue
		}
		if h := fieldText(rec, "harness"); h != "" {
			key := strings.ToLower(h)
			if _, exists := seen[key]; !exists {
				seen[key] = h
			}
		}
	}

	out := make([]values.Record, 0, len(seen))
	for _, h := range seen {
		title := h
		if hRec, lerr := s.reader.Load(values.Ref{Kind: harnessKind, ID: h}); lerr == nil && !hRec.Ref().IsZero() {
			title = firstNonEmpty(fieldText(hRec, "label"), hRec.HumanTitle(), h)
		}
		out = append(out, values.NewRecord(
			values.Ref{Kind: harnessKind, ID: h},
			values.Schema{Kind: harnessKind},
			values.Map{"id": h, "title": title},
			nil,
			nil,
		))
	}

	sortRecordsByTitle(out)
	if cacheable {
		s.putFilterList(rev, "harnesses", out)
	}
	return out, nil
}

// ActiveStatuses returns distinct turn statuses present on non-archived turns,
// labeled and ordered canonically, cached per store rev.
func (s *Service) ActiveStatuses() ([]values.Record, error) {
	if s == nil || s.reader == nil {
		return nil, nil
	}
	rev, cacheable, _ := s.cacheState()
	if cacheable {
		if cached, hit := s.cachedFilterList(rev, "statuses"); hit {
			return cached, nil
		}
	}

	all, err := s.reader.Query(values.QuerySpec{Kind: turnKind})
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	for _, rec := range all.Items() {
		if strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
			continue
		}
		if st := strings.ToLower(fieldText(rec, "turnStatus")); st != "" {
			seen[st] = true
		}
	}

	out := make([]values.Record, 0, len(seen))
	for st := range seen {
		label := turnStatusLabel(st)
		out = append(out, values.NewRecord(
			values.Ref{Kind: turnStatusKind, ID: st},
			values.Schema{Kind: turnStatusKind},
			values.Map{"id": st, "title": label, "value": st},
			nil,
			nil,
		))
	}

	slices.SortFunc(out, func(a, b values.Record) int {
		ra := turnStatusCanonicalRank(a.Ref().ID)
		rb := turnStatusCanonicalRank(b.Ref().ID)
		if c := cmp.Compare(ra, rb); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(fieldText(a, "title")), strings.ToLower(fieldText(b, "title")))
	})

	if cacheable {
		s.putFilterList(rev, "statuses", out)
	}
	return out, nil
}

func sortRecordsByTitle(rows []values.Record) {
	slices.SortFunc(rows, func(a, b values.Record) int {
		ta := strings.ToLower(fieldText(a, "title"))
		tb := strings.ToLower(fieldText(b, "title"))
		if c := strings.Compare(ta, tb); c != 0 {
			return c
		}
		return strings.Compare(a.Ref().ID, b.Ref().ID)
	})
}

func turnStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running":
		return "Running"
	case "done":
		return "Done"
	case "needs_input":
		return "Needs Input"
	case "interrupted":
		return "Interrupted"
	default:
		return status
	}
}

func turnStatusCanonicalRank(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running":
		return 0
	case "done":
		return 1
	case "needs_input":
		return 2
	case "interrupted":
		return 3
	default:
		return 4
	}
}
