package promptfeed

import (
	"maps"
	"slices"
	"strings"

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

// collapseByPane partitions turns by pane, selects each pane's latest burst as one live card,
// prioritizes an actively running newest turn as the winner, attaches the pane's total turn count,
// and sorts the resulting per-pane groups according to sortExpr.
func collapseByPane(
	reader values.GraphReader,
	paneTitles *paneTitleCache,
	rows []values.Record,
	sortExpr string,
	dedupe bool,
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
		var group turnGroup
		if dedupe {
			bursts := collapseConsecutiveTurns(paneTurns)
			group = bursts[0]
		} else {
			group = newSingleTurnGroup(paneTurns[0])
		}
		// An actively working newest turn always wins so the pane card reflects live running state.
		if strings.EqualFold(fieldText(paneTurns[0], "turnStatus"), "running") {
			group = newTurnGroup(paneTurns[0], group.memberRecords())
		}
		groups = append(groups, group.withPaneCount(len(paneTurns)))
	}

	sortTurnGroups(reader, paneTitles, groups, sortExpr)
	return groups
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
		a, b := ga.winnerRecord(), gb.winnerRecord()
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
