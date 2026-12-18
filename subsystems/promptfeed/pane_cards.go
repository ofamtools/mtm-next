package promptfeed

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const maxMultiPanePushdown = 12

// queryTurnsByPanes fetches turns for a bounded set of panes using per-pane SQL pushdown
// and merges the deduplicated results.
func (s *Service) queryTurnsByPanes(paneSet map[string]bool) ([]values.Record, []values.Field, error) {
	var items []values.Record
	var allFields []values.Field
	seen := make(map[string]bool)
	for _, paneID := range slices.Sorted(maps.Keys(paneSet)) {
		all, err := s.reader.Query(values.QuerySpec{
			Kind:  turnKind,
			Where: values.Map{"pane": values.Ref{Kind: paneKind, ID: paneID}},
			Limit: panePushdownLimit,
		})
		if err != nil {
			return nil, nil, err
		}
		if len(allFields) == 0 {
			allFields = all.AllFields()
		}
		for _, rec := range all.Items() {
			id := rec.Ref().ID
			if id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			items = append(items, rec)
		}
	}
	return items, allFields, nil
}

// collapseByPane partitions turns by pane, selects each pane's requested turn burst
// (defaulting to latest = index 0), prioritizes an actively running newest turn when at
// index 0, anchors card ordering to each pane's latest turn so cards never jump while
// paging, and attaches paneTurnIndex + paneTurnCount.
func collapseByPane(
	reader values.GraphReader,
	paneTitles *paneTitleCache,
	rows []values.Record,
	sortExpr string,
	dedupe bool,
	paneTurnIndices map[string]int,
) []turnGroup {
	if len(rows) == 0 {
		return nil
	}
	byPane := make(map[string][]values.Record)
	order := make([]string, 0)
	for _, rec := range rows {
		key := paneGroupKey(rec)
		if _, exists := byPane[key]; !exists {
			order = append(order, key)
		}
		byPane[key] = append(byPane[key], rec)
	}

	groups := make([]turnGroup, 0, len(order))
	for _, key := range order {
		paneTurns := byPane[key]
		slices.SortStableFunc(paneTurns, func(a, b values.Record) int {
			return compareTurnTime(a, b, true)
		})
		var bursts []turnGroup
		if dedupe {
			bursts = collapseConsecutiveTurns(paneTurns)
		} else {
			bursts = singleTurnGroups(paneTurns)
		}
		if len(bursts) == 0 {
			continue
		}
		anchor := bursts[0].winnerRecord()
		if strings.EqualFold(fieldText(paneTurns[0], "turnStatus"), "running") {
			anchor = paneTurns[0]
		}
		offset := lookupPaneTurnIndex(paneTurnIndices, key)
		if offset < 0 {
			offset = 0
		}
		if offset >= len(bursts) {
			offset = len(bursts) - 1
		}
		group := bursts[offset]
		// An actively working newest turn always wins when viewing latest (index 0).
		if offset == 0 && strings.EqualFold(fieldText(paneTurns[0], "turnStatus"), "running") {
			group = newTurnGroup(paneTurns[0], group.memberRecords())
		}
		groups = append(groups, group.withPanePaging(offset, len(bursts), anchor))
	}

	sortTurnGroups(reader, paneTitles, groups, sortExpr)
	return groups
}

// PaneTurnAt hydrates the turn at offset (0 = newest) for paneID using spec's active filters.
func (s *Service) PaneTurnAt(spec QueryFilterSpec, paneID string, offset int) (values.Record, int, int, bool) {
	paneID = strings.TrimPrefix(strings.TrimSpace(paneID), paneKind+":")
	if s == nil || s.reader == nil || paneID == "" {
		return values.Record{}, 0, 0, false
	}
	key := strings.ToLower(paneID)
	q := spec
	q.GroupByPane = true
	q.Panes = []string{paneID}
	q.Page = 1
	q.PageSize = 1
	q.PaneTurnIndices = map[string]int{key: max(0, offset)}
	set, err := s.QueryTurns(q)
	if err != nil || set.Len() == 0 {
		return values.Record{}, 0, 0, false
	}
	rec := set.Items()[0]
	raw := values.Args(rec.Raw())
	return rec, raw.Int("paneTurnIndex", 0), raw.Int("paneTurnCount", 0), true
}

// ActivePanes returns only panes that have at least one non-archived turn, sorted
// by most recent prompt first (tie-breaking by title then pane ID) and cached per store rev.
func (s *Service) ActivePanes() ([]values.Record, error) {
	if s == nil || s.reader == nil {
		return nil, nil
	}
	rev, cacheable, paneTitles := s.cacheState()
	if cacheable {
		if cached, hit := s.cachedActivePanes(rev); hit {
			return cached, nil
		}
	}

	all, err := s.reader.Query(values.QuerySpec{Kind: turnKind})
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int)
	origIDs := make(map[string]string)
	sampleTurns := make(map[string]values.Record)
	latestAt := make(map[string]time.Time)
	hasLatest := make(map[string]bool)
	for _, rec := range all.Items() {
		if strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
			continue
		}
		paneRef := turnPaneRef(rec)
		if paneRef.IsZero() {
			continue
		}
		origID := strings.TrimSpace(paneRef.ID)
		if origID == "" {
			continue
		}
		lowerID := strings.ToLower(origID)
		counts[lowerID]++
		if _, exists := origIDs[lowerID]; !exists {
			origIDs[lowerID] = origID
			sampleTurns[lowerID] = rec
		}
		if ts, ok := turnTimestamp(rec); ok {
			if !hasLatest[lowerID] || ts.After(latestAt[lowerID]) {
				latestAt[lowerID] = ts
				hasLatest[lowerID] = true
				sampleTurns[lowerID] = rec
			}
		}
	}

	if len(counts) > 10 {
		paneTitles.ensureAllLoaded(s.reader)
	} else {
		for _, origID := range origIDs {
			paneTitles.ensureLoaded(s.reader, values.Ref{Kind: paneKind, ID: origID})
		}
	}

	type activePaneEntry struct {
		record    values.Record
		latestAt  time.Time
		hasLatest bool
	}
	entries := make([]activePaneEntry, 0, len(counts))
	for lowerID, count := range counts {
		origID := origIDs[lowerID]
		resolvedTitle := paneTitles.titleOf(origID)
		if resolvedTitle == "" {
			sample := sampleTurns[lowerID]
			if existing := fieldText(sample, values.TurnPaneTitleField); existing != "" && existing != origID {
				resolvedTitle = existing
			} else {
				resolvedTitle = fallbackPaneTitle(sample, origID)
			}
		}
		fields := values.Map{
			"id":        origID,
			"title":     resolvedTitle,
			"turnCount": count,
		}
		if hasLatest[lowerID] {
			fields["lastPromptAt"] = latestAt[lowerID].UTC().Format(time.RFC3339Nano)
		}
		entries = append(entries, activePaneEntry{
			record: values.NewRecord(
				values.Ref{Kind: paneKind, ID: origID},
				values.Schema{Kind: paneKind},
				fields,
				nil,
				nil,
			),
			latestAt:  latestAt[lowerID],
			hasLatest: hasLatest[lowerID],
		})
	}

	slices.SortFunc(entries, func(a, b activePaneEntry) int {
		if a.hasLatest != b.hasLatest {
			if a.hasLatest {
				return -1
			}
			return 1
		}
		if a.hasLatest && !a.latestAt.Equal(b.latestAt) {
			if a.latestAt.After(b.latestAt) {
				return -1
			}
			return 1
		}
		ta := strings.ToLower(fieldText(a.record, "title"))
		tb := strings.ToLower(fieldText(b.record, "title"))
		if c := strings.Compare(ta, tb); c != 0 {
			return c
		}
		return strings.Compare(a.record.Ref().ID, b.record.Ref().ID)
	})

	out := make([]values.Record, len(entries))
	for i, e := range entries {
		out[i] = e.record
	}

	if cacheable {
		s.putActivePanes(rev, out)
	}
	return out, nil
}

func lookupPaneTurnIndex(indices map[string]int, key string) int {
	if len(indices) == 0 || key == "" {
		return 0
	}
	if v, ok := indices[key]; ok {
		return v
	}
	for k, v := range indices {
		norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(k), paneKind+":"))
		if norm == key {
			return v
		}
	}
	return 0
}

func itoaSimple(n int) string {
	return strconv.Itoa(n)
}

func paneGroupKey(rec values.Record) string {
	if paneID := strings.ToLower(strings.TrimSpace(turnPaneRef(rec).ID)); paneID != "" {
		return paneID
	}
	return "turn:" + rec.Ref().ID
}

func sortTurnGroups(reader values.GraphReader, paneTitles *paneTitleCache, groups []turnGroup, sortExpr string) {
	mode := strings.ToLower(strings.TrimSpace(sortExpr))
	slices.SortStableFunc(groups, func(ga, gb turnGroup) int {
		a, b := ga.sortRecord(), gb.sortRecord()
		switch mode {
		case "createdat asc", "oldest":
			return compareTurnTime(a, b, false)
		case "turnstatus asc", "turnstatus":
			if c := strings.Compare(strings.ToLower(fieldText(a, "turnStatus")), strings.ToLower(fieldText(b, "turnStatus"))); c != 0 {
				return c
			}
			return compareTurnTime(a, b, true)
		case "turnstatus desc":
			if c := strings.Compare(strings.ToLower(fieldText(b, "turnStatus")), strings.ToLower(fieldText(a, "turnStatus"))); c != 0 {
				return c
			}
			return compareTurnTime(a, b, true)
		case "panetitle asc", "panetitle":
			pa := strings.ToLower(resolvePaneTitle(reader, paneTitles, a))
			pb := strings.ToLower(resolvePaneTitle(reader, paneTitles, b))
			if c := strings.Compare(pa, pb); c != 0 {
				return c
			}
			return compareTurnTime(a, b, true)
		case "panetitle desc":
			pa := strings.ToLower(resolvePaneTitle(reader, paneTitles, a))
			pb := strings.ToLower(resolvePaneTitle(reader, paneTitles, b))
			if c := strings.Compare(pb, pa); c != 0 {
				return c
			}
			return compareTurnTime(a, b, true)
		default:
			return compareTurnTime(a, b, true)
		}
	})
}
