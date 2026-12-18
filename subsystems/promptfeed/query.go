package promptfeed

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const defaultPageSize = 10

// QueryFilterSpec specifies filter, sort, and pagination parameters for Prompt Feed turns.
type QueryFilterSpec struct {
	Search    string
	Panes     []string
	Tasks     []string
	Tags      []string
	Harnesses []string
	Statuses  []string
	FromDate  string
	ToDate    string
	Sort      string
	Page      int
	PageSize  int
}

// QueryTurns filters, sorts, paginates, and lazily hydrates turn records for the current page.
func (s *Service) QueryTurns(spec QueryFilterSpec) (values.RecordSet, error) {
	page := max(spec.Page, 1)
	pageSize := spec.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	pg := values.NewPagination(page, pageSize)
	querySpec := values.QuerySpec{Kind: turnKind, Page: pg}
	if s == nil || s.reader == nil {
		return values.NewPagedRecordSet(nil, nil, querySpec, *pg, 0), nil
	}

	all, err := s.reader.Query(values.QuerySpec{Kind: turnKind})
	if err != nil {
		return values.RecordSet{}, err
	}

	search := strings.ToLower(strings.TrimSpace(spec.Search))
	paneSet := normalizedIDSet(spec.Panes, paneKind)
	taskSet := normalizedIDSet(spec.Tasks, taskKind)
	tagSet := normalizedLowerSet(spec.Tags)
	harnessSet := normalizedLowerSet(spec.Harnesses)
	statusSet := normalizedLowerSet(spec.Statuses)
	now := s.currentTime()
	fromTime, hasFrom := parseDateBound(spec.FromDate, now, false)
	toTime, hasTo := parseDateBound(spec.ToDate, now, true)

	paneTitles := newPaneTitleCache()
	items := all.Items()
	matched := make([]values.Record, 0, len(items))
	for _, rec := range items {
		if len(paneSet) > 0 {
			paneRef := turnPaneRef(rec)
			if !paneSet[strings.ToLower(paneRef.ID)] {
				continue
			}
		}
		if len(taskSet) > 0 && !matchesTaskFilter(s.reader, paneTitles, rec, taskSet) {
			continue
		}
		if len(harnessSet) > 0 && !harnessSet[strings.ToLower(fieldText(rec, "harness"))] {
			continue
		}
		if len(statusSet) > 0 && !statusSet[strings.ToLower(fieldText(rec, "turnStatus"))] {
			continue
		}
		if hasFrom || hasTo {
			ts, ok := turnTimestamp(rec)
			if !ok {
				continue
			}
			if hasFrom && ts.Before(fromTime) {
				continue
			}
			if hasTo && ts.After(toTime) {
				continue
			}
		}
		if len(tagSet) > 0 && !s.matchesTags(rec.Ref(), tagSet) {
			continue
		}
		if search != "" && !matchesTurnSearch(s.reader, paneTitles, rec, search) {
			continue
		}
		matched = append(matched, rec)
	}

	sortTurns(s.reader, paneTitles, matched, spec.Sort)

	total := len(matched)
	start := min((page-1)*pageSize, total)
	end := min(start+pageSize, total)
	dotsIdx := newDotIndex(s.reader)
	hydrated := make([]values.Record, 0, end-start)
	for _, rec := range matched[start:end] {
		hydrated = append(hydrated, s.hydrateTurnWithCaches(rec, paneTitles, dotsIdx))
	}

	return values.NewPagedRecordSet(hydrated, s.reader, querySpec, *pg, total).WithFields(all.AllFields()), nil
}

func matchesTaskFilter(reader values.GraphReader, paneTitles *paneTitleCache, rec values.Record, wanted map[string]bool) bool {
	if taskRef := recordTaskRef(rec); !taskRef.IsZero() && wanted[strings.ToLower(taskRef.ID)] {
		return true
	}
	if paneTaskID := resolvePaneTaskID(reader, paneTitles, rec); paneTaskID != "" && wanted[strings.ToLower(paneTaskID)] {
		return true
	}
	return false
}

func (s *Service) matchesTags(turnRef values.Ref, wanted map[string]bool) bool {
	tags, err := s.reader.Related(turnRef, tagKind)
	if err != nil {
		return false
	}
	for _, tag := range tags {
		if tag.Kind() != tagKind {
			continue
		}
		for _, candidate := range []string{
			tag.Ref().ID,
			tag.Ref().String(),
			fieldText(tag, "title"),
			fieldText(tag, "name"),
			fieldText(tag, "slug"),
		} {
			if c := strings.ToLower(strings.TrimSpace(candidate)); c != "" && wanted[c] {
				return true
			}
		}
	}
	return false
}

func matchesTurnSearch(reader values.GraphReader, paneTitles *paneTitleCache, rec values.Record, query string) bool {
	for _, name := range []string{"prompt", "response", "summary", "title", "harness"} {
		text := fieldText(rec, name)
		if name == "summary" {
			text = sanitizeTurnSummary(text)
		}
		if strings.Contains(strings.ToLower(text), query) {
			return true
		}
	}
	if paneTitle := resolvePaneTitle(reader, paneTitles, rec); paneTitle != "" {
		if strings.Contains(strings.ToLower(paneTitle), query) {
			return true
		}
	}
	return false
}

func sortTurns(reader values.GraphReader, paneTitles *paneTitleCache, rows []values.Record, sortExpr string) {
	mode := strings.ToLower(strings.TrimSpace(sortExpr))
	slices.SortStableFunc(rows, func(a, b values.Record) int {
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

func compareTurnTime(a, b values.Record, desc bool) int {
	ta, oka := turnTimestamp(a)
	tb, okb := turnTimestamp(b)
	switch {
	case oka && okb:
		if c := ta.Compare(tb); c != 0 {
			if desc {
				return -c
			}
			return c
		}
	case oka != okb:
		if oka {
			return -1
		}
		return 1
	}
	if desc {
		return cmp.Compare(b.Ref().ID, a.Ref().ID)
	}
	return cmp.Compare(a.Ref().ID, b.Ref().ID)
}

func recordRef(rec values.Record, field, fallbackKind string) values.Ref {
	f := rec.Field(field)
	if ref, ok := f.AsRef(); ok {
		return ref
	}
	if m, ok := f.Value.(values.Map); ok {
		id := strings.TrimSpace(values.Args(m).String("id", ""))
		kind := strings.TrimSpace(values.Args(m).String("kind", fallbackKind))
		if id != "" && kind != "" {
			return values.Ref{Kind: kind, ID: id}
		}
		return values.Ref{}
	}
	raw, ok := f.Value.(string)
	if !ok {
		return values.Ref{}
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return values.Ref{}
	}
	if ref, ok := values.ParseRef(raw); ok {
		return ref
	}
	id := strings.TrimSpace(strings.TrimPrefix(raw, fallbackKind+":"))
	if id == "" {
		return values.Ref{}
	}
	return values.Ref{Kind: fallbackKind, ID: id}
}

func turnPaneRef(rec values.Record) values.Ref   { return recordRef(rec, "pane", paneKind) }
func recordTurnRef(rec values.Record) values.Ref { return recordRef(rec, "turn", turnKind) }
func recordTaskRef(rec values.Record) values.Ref { return recordRef(rec, "task", taskKind) }

type paneTitleCache struct {
	titles     map[string]string
	taskIDs    map[string]string
	loaded     map[string]bool
	queriedAll bool
}

func newPaneTitleCache() *paneTitleCache {
	return &paneTitleCache{
		titles:  map[string]string{},
		taskIDs: map[string]string{},
		loaded:  map[string]bool{},
	}
}

func ensurePaneMetaLoaded(reader values.GraphReader, cache *paneTitleCache, paneRef values.Ref) {
	if paneRef.IsZero() || cache == nil || cache.loaded[paneRef.ID] {
		return
	}
	cache.loaded[paneRef.ID] = true
	if reader == nil {
		return
	}
	foundPane := false
	if paneRec, err := reader.Load(paneRef); err == nil && !paneRec.Ref().IsZero() {
		foundPane = true
		title := firstNonEmpty(fieldText(paneRec, "title"), fieldText(paneRec, "name"))
		if title != "" && title != paneRef.ID {
			cache.titles[paneRef.ID] = title
		}
		if tRef := recordTaskRef(paneRec); !tRef.IsZero() {
			cache.taskIDs[paneRef.ID] = tRef.ID
		}
	}
	if (!foundPane || cache.titles[paneRef.ID] == "") && !cache.queriedAll {
		cache.queriedAll = true
		if set, err := reader.Query(values.QuerySpec{Kind: paneKind, IncludeArchived: true}); err == nil {
			for _, paneRec := range set.Items() {
				id := paneRec.Ref().ID
				if id == "" {
					continue
				}
				cache.loaded[id] = true
				if t := firstNonEmpty(fieldText(paneRec, "title"), fieldText(paneRec, "name")); t != "" && t != id {
					cache.titles[id] = t
				}
				if tRef := recordTaskRef(paneRec); !tRef.IsZero() {
					cache.taskIDs[id] = tRef.ID
				}
			}
		}
	}
}

func resolvePaneTaskID(reader values.GraphReader, cache *paneTitleCache, rec values.Record) string {
	paneRef := turnPaneRef(rec)
	if paneRef.IsZero() {
		return ""
	}
	if cache == nil {
		cache = newPaneTitleCache()
	}
	ensurePaneMetaLoaded(reader, cache, paneRef)
	return cache.taskIDs[paneRef.ID]
}

func resolvePaneTitle(reader values.GraphReader, cache *paneTitleCache, rec values.Record) string {
	paneRef := turnPaneRef(rec)
	if paneRef.IsZero() {
		return fieldText(rec, values.TurnPaneTitleField)
	}
	if cache == nil {
		cache = newPaneTitleCache()
	}
	ensurePaneMetaLoaded(reader, cache, paneRef)
	if title := cache.titles[paneRef.ID]; title != "" {
		return title
	}
	if existing := fieldText(rec, values.TurnPaneTitleField); existing != "" && existing != paneRef.ID {
		return existing
	}
	return fallbackPaneTitle(rec, paneRef.ID)
}

func fallbackPaneTitle(rec values.Record, paneID string) string {
	short := shortID(paneID, 6)
	if harness := fieldText(rec, "harness"); harness != "" {
		if short != "" {
			return harness + " · " + short
		}
		return harness
	}
	if short != "" {
		return "Pane " + short
	}
	return "Pane"
}

func shortID(id string, maxLen int) string {
	id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), paneKind+":"))
	runes := []rune(id)
	if maxLen > 0 && len(runes) > maxLen {
		return string(runes[:maxLen])
	}
	return id
}

func sanitizeTurnSummary(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.EqualFold(trimmed, "NO_TOOL_CALL") {
		return ""
	}
	return trimmed
}

func turnTimestamp(rec values.Record) (time.Time, bool) {
	for _, field := range []string{"createdAt", "startedAt"} {
		if ts, ok := parseTimestamp(fieldText(rec, field)); ok {
			return ts, true
		}
	}
	return time.Time{}, false
}

func parseTimestamp(text string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.Parse(layout, text); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func parseDateBound(raw string, now time.Time, endOfDay bool) (time.Time, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.Parse(layout, text); err == nil {
			t = t.UTC()
			if layout == time.DateOnly && endOfDay {
				t = t.Add(24*time.Hour - time.Nanosecond)
			}
			return t, true
		}
	}
	lower := strings.ToLower(text)
	switch lower {
	case "today":
		day := now.UTC().Truncate(24 * time.Hour)
		if endOfDay {
			day = day.Add(24*time.Hour - time.Nanosecond)
		}
		return day, true
	case "yesterday":
		day := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
		if endOfDay {
			day = day.Add(24*time.Hour - time.Nanosecond)
		}
		return day, true
	}
	if strings.HasPrefix(lower, "-") || strings.HasPrefix(lower, "+") {
		if days, found := strings.CutSuffix(lower, "d"); found {
			if amount, err := time.ParseDuration(days + "h"); err == nil &&
				amount >= math.MinInt64/24 && amount <= math.MaxInt64/24 {
				return now.UTC().Add(amount * 24), true
			}
		}
		if weeks, found := strings.CutSuffix(lower, "w"); found {
			if amount, err := time.ParseDuration(weeks + "h"); err == nil &&
				amount >= math.MinInt64/(24*7) && amount <= math.MaxInt64/(24*7) {
				return now.UTC().Add(amount * 24 * 7), true
			}
		}
		if d, err := time.ParseDuration(lower); err == nil {
			return now.UTC().Add(d), true
		}
	}
	return time.Time{}, false
}

func normalizedLowerSet(items []string) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]bool, len(items))
	for _, item := range items {
		if trimmed := strings.ToLower(strings.TrimSpace(item)); trimmed != "" {
			out[trimmed] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizedIDSet(items []string, kind string) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	prefix := strings.ToLower(kind) + ":"
	out := make(map[string]bool, len(items))
	for _, item := range items {
		trimmed := strings.ToLower(strings.TrimSpace(item))
		trimmed = strings.TrimPrefix(trimmed, prefix)
		if trimmed != "" {
			out[trimmed] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
