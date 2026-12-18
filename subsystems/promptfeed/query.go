package promptfeed

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	defaultPageSize     = 10
	panePushdownLimit   = 1_000_000
	maxDedupeFastFetch  = 120
	minDedupeFastFetch  = 40
	page1DedupeMaxFetch = 60
)

// QueryFilterSpec specifies filter, sort, and pagination parameters for Prompt Feed turns.
type QueryFilterSpec struct {
	Search          string
	Panes           []string
	Tasks           []string
	Tags            []string
	Harnesses       []string
	Statuses        []string
	FromDate        string
	ToDate          string
	Sort            string
	Page            int
	PageSize        int
	DedupeTurns     bool
	GroupByPane     bool
	PaneTurnIndices map[string]int
}

// CountTurns returns the total matching turn count, total pages, and clamped page
// number for spec without hydrating dots or pane titles.
func (s *Service) CountTurns(spec QueryFilterSpec) (totalItems, totalPages, page int, err error) {
	reqPage := max(spec.Page, 1)
	pageSize := spec.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	finish := func(total int) (int, int, int, error) {
		pages := 1
		if total > 0 {
			pages = (total + pageSize - 1) / pageSize
		}
		return total, pages, min(reqPage, pages), nil
	}
	if s == nil || s.reader == nil {
		return finish(0)
	}

	rev, cacheable, paneTitles := s.cacheState()
	now := s.currentTime()
	cacheKey := filterCacheKey(spec, now)
	if cacheable {
		if total, ok := s.cachedCount(rev, cacheKey); ok {
			return finish(total)
		}
	}

	fromTime, hasFrom := parseDateBound(spec.FromDate, now, false)
	toTime, hasTo := parseDateBound(spec.ToDate, now, true)

	if desc, fastOK := isFastPathUnfiltered(spec); fastOK && !hasFrom && !hasTo {
		if !spec.DedupeTurns {
			set, qerr := s.reader.Query(values.QuerySpec{
				Kind:   turnKind,
				SortBy: "createdAt",
				Desc:   desc,
				Page:   values.NewPagination(1, 1),
			})
			if qerr != nil {
				return 0, 1, 1, qerr
			}
			total := set.TotalItems()
			if cacheable {
				s.putCount(rev, cacheKey, total)
			}
			return finish(total)
		}
		if fetchSize := boundedDedupeFetchSize(reqPage, pageSize); fetchSize > 0 {
			set, qerr := s.reader.Query(values.QuerySpec{
				Kind:   turnKind,
				SortBy: "createdAt",
				Desc:   desc,
				Page:   values.NewPagination(1, fetchSize),
			})
			if qerr != nil {
				return 0, 1, 1, qerr
			}
			if set.IsPaged() {
				rawItems := set.Items()
				rawTotal := set.TotalItems()
				groups := collapseConsecutiveTurns(rawItems)
				exhausted := len(rawItems) < fetchSize || rawTotal <= len(rawItems)
				total := len(groups)
				if !exhausted {
					total = max(len(groups), rawTotal-(len(rawItems)-len(groups)))
				}
				if cacheable {
					s.putCount(rev, cacheKey, total)
					if exhausted {
						s.putFiltered(rev, cacheKey, newFilteredCacheEntry(groups, set.AllFields()))
					}
				}
				return finish(total)
			}
			items := slices.Clone(set.Items())
			sortTurns(s.reader, paneTitles, items, spec.Sort)
			groups := collapseConsecutiveTurns(items)
			if cacheable {
				s.putFiltered(rev, cacheKey, newFilteredCacheEntry(groups, set.AllFields()))
			}
			return finish(len(groups))
		}
	}

	groups, allFields, qerr := s.computeFilteredGroups(spec, paneTitles, now, fromTime, hasFrom, toTime, hasTo)
	if qerr != nil {
		return 0, 1, 1, qerr
	}
	if cacheable {
		s.putFiltered(rev, cacheKey, newFilteredCacheEntry(groups, allFields))
	}
	return finish(len(groups))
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

	rev, cacheable, paneTitles := s.cacheState()
	now := s.currentTime()
	fromTime, hasFrom := parseDateBound(spec.FromDate, now, false)
	toTime, hasTo := parseDateBound(spec.ToDate, now, true)
	cacheKey := filterCacheKey(spec, now)

	// Fast Path A: Unfiltered + standard createdAt sort without date bounds uses SQL LIMIT/OFFSET pushdown.
	if desc, fastOK := isFastPathUnfiltered(spec); fastOK && !hasFrom && !hasTo {
		if !spec.DedupeTurns {
			all, err := s.reader.Query(values.QuerySpec{
				Kind:   turnKind,
				SortBy: "createdAt",
				Desc:   desc,
				Page:   pg,
			})
			if err != nil {
				return values.RecordSet{}, err
			}
			var pageGroups []turnGroup
			var total int
			if all.IsPaged() {
				pageGroups = singleTurnGroups(all.Items())
				total = all.TotalItems()
			} else {
				items := slices.Clone(all.Items())
				sortTurns(s.reader, paneTitles, items, spec.Sort)
				total = len(items)
				start := min((page-1)*pageSize, total)
				end := min(start+pageSize, total)
				pageGroups = singleTurnGroups(items[start:end])
			}
			if cacheable {
				s.putCount(rev, cacheKey, total)
			}
			hydrated := s.hydratePageGroups(pageGroups, paneTitles, now)
			return values.NewPagedRecordSet(hydrated, s.reader, querySpec, *pg, total).WithFields(all.AllFields()), nil
		}

		if cacheable {
			if entry, hit := s.cachedFiltered(rev, cacheKey); hit {
				return s.sliceAndHydrateGroups(entry.turnGroups(), entry.allFields(), paneTitles, querySpec, pg, page, pageSize, now), nil
			}
		}
		if fetchSize := boundedDedupeFetchSize(page, pageSize); fetchSize > 0 {
			all, err := s.reader.Query(values.QuerySpec{
				Kind:   turnKind,
				SortBy: "createdAt",
				Desc:   desc,
				Page:   values.NewPagination(1, fetchSize),
			})
			if err != nil {
				return values.RecordSet{}, err
			}
			if all.IsPaged() {
				rawItems := all.Items()
				rawTotal := all.TotalItems()
				groups := collapseConsecutiveTurns(rawItems)
				needGroups := page*pageSize + 1
				exhausted := len(rawItems) < fetchSize || rawTotal <= len(rawItems)
				if exhausted || len(groups) >= needGroups {
					total := len(groups)
					if !exhausted {
						total = max(len(groups), rawTotal-(len(rawItems)-len(groups)))
					}
					if cacheable {
						s.putCount(rev, cacheKey, total)
						if exhausted {
							s.putFiltered(rev, cacheKey, newFilteredCacheEntry(groups, all.AllFields()))
						}
					}
					start := min((page-1)*pageSize, len(groups))
					end := min(start+pageSize, len(groups))
					hydrated := s.hydratePageGroups(groups[start:end], paneTitles, now)
					return values.NewPagedRecordSet(hydrated, s.reader, querySpec, *pg, total).WithFields(all.AllFields()), nil
				}
			} else {
				items := slices.Clone(all.Items())
				sortTurns(s.reader, paneTitles, items, spec.Sort)
				groups := collapseConsecutiveTurns(items)
				if cacheable {
					s.putFiltered(rev, cacheKey, newFilteredCacheEntry(groups, all.AllFields()))
				}
				return s.sliceAndHydrateGroups(groups, all.AllFields(), paneTitles, querySpec, pg, page, pageSize, now), nil
			}
		}
	}

	// Fast Path B: Rev-cached filtered/sorted groups + SQL pushdown on date bounds or single pane.
	if cacheable {
		if entry, hit := s.cachedFiltered(rev, cacheKey); hit {
			return s.sliceAndHydrateGroups(entry.turnGroups(), entry.allFields(), paneTitles, querySpec, pg, page, pageSize, now), nil
		}
	}

	groups, allFields, err := s.computeFilteredGroups(spec, paneTitles, now, fromTime, hasFrom, toTime, hasTo)
	if err != nil {
		return values.RecordSet{}, err
	}
	if cacheable {
		s.putFiltered(rev, cacheKey, newFilteredCacheEntry(groups, allFields))
	}
	return s.sliceAndHydrateGroups(groups, allFields, paneTitles, querySpec, pg, page, pageSize, now), nil
}

func (s *Service) sliceAndHydrateGroups(
	groups []turnGroup,
	allFields []values.Field,
	paneTitles *paneTitleCache,
	querySpec values.QuerySpec,
	pg *values.Pagination,
	page, pageSize int,
	now time.Time,
) values.RecordSet {
	total := len(groups)
	start := min((page-1)*pageSize, total)
	end := min(start+pageSize, total)
	hydrated := s.hydratePageGroups(groups[start:end], paneTitles, now)
	return values.NewPagedRecordSet(hydrated, s.reader, querySpec, *pg, total).WithFields(allFields)
}

func (s *Service) hydratePageGroups(pageGroups []turnGroup, paneTitles *paneTitleCache, now time.Time) []values.Record {
	if len(pageGroups) == 0 {
		return nil
	}
	dotsIdx := newWindowedDotIndex(s.reader, pageGroups, now)
	hydrated := make([]values.Record, 0, len(pageGroups))
	for _, group := range pageGroups {
		hydrated = append(hydrated, s.hydrateGroupWithCaches(group, paneTitles, dotsIdx))
	}
	return hydrated
}

func (s *Service) computeFilteredGroups(
	spec QueryFilterSpec,
	paneTitles *paneTitleCache,
	now time.Time,
	fromTime time.Time, hasFrom bool,
	toTime time.Time, hasTo bool,
) ([]turnGroup, []values.Field, error) {
	search := strings.ToLower(strings.TrimSpace(spec.Search))
	paneSet := normalizedIDSet(spec.Panes, paneKind)
	taskSet := normalizedIDSet(spec.Tasks, taskKind)
	tagSet := normalizedLowerSet(spec.Tags)
	harnessSet := normalizedLowerSet(spec.Harnesses)
	statusSet := normalizedLowerSet(spec.Statuses)

	var allowedTaggedTurns map[string]bool
	useTagIndex := false
	if len(tagSet) > 0 {
		if indexed, ok := s.resolveTaggedTurnIDs(tagSet); ok {
			allowedTaggedTurns = indexed
			useTagIndex = true
		}
	}

	var items []values.Record
	var allFields []values.Field
	if useTagIndex && len(allowedTaggedTurns) <= 200 {
		items = make([]values.Record, 0, len(allowedTaggedTurns))
		for id := range allowedTaggedTurns {
			rec, lerr := s.reader.Load(values.Ref{Kind: turnKind, ID: id})
			if lerr != nil || rec.Ref().IsZero() || strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
				continue
			}
			items = append(items, rec)
		}
		if schema, ok := s.reader.Schema(turnKind); ok {
			allFields = schema.Fields
		}
	} else {
		candidateQuery := values.QuerySpec{Kind: turnKind}
		var queryClauses []string
		if hasFrom || hasTo {
			if dq := buildDateRangeQuery(fromTime, hasFrom, toTime, hasTo); dq != "" {
				queryClauses = append(queryClauses, dq)
			}
		}
		if search != "" {
			if _, isReal := s.reader.(relationEdgeReader); isReal {
				if pushTerms := safeSearchPushdown(s.reader, paneTitles, search); pushTerms != "" {
					queryClauses = append(queryClauses, pushTerms)
				}
			}
		}
		if len(queryClauses) == 0 && len(paneSet) > 1 && len(paneSet) <= maxMultiPanePushdown {
			var err error
			items, allFields, err = s.queryTurnsByPanes(paneSet)
			if err != nil {
				return nil, nil, err
			}
		} else {
			switch {
			case len(queryClauses) > 0:
				candidateQuery.Query = strings.Join(queryClauses, " ")
			case len(paneSet) == 1:
				for paneID := range paneSet {
					candidateQuery.Where = values.Map{"pane": values.Ref{Kind: paneKind, ID: paneID}}
					candidateQuery.Limit = panePushdownLimit
				}
			}
			all, err := s.reader.Query(candidateQuery)
			if err != nil {
				return nil, nil, err
			}
			items = all.Items()
			allFields = all.AllFields()
		}
	}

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
		if len(tagSet) > 0 {
			if useTagIndex {
				if !allowedTaggedTurns[rec.Ref().ID] {
					continue
				}
			} else if !s.matchesTags(rec, tagSet) {
				continue
			}
		}
		if search != "" && !matchesTurnSearch(s.reader, paneTitles, rec, search) {
			continue
		}
		matched = append(matched, rec)
	}

	var groups []turnGroup
	if spec.GroupByPane {
		groups = collapseByPane(s.reader, paneTitles, matched, spec.Sort, spec.DedupeTurns, spec.PaneTurnIndices)
	} else {
		sortTurns(s.reader, paneTitles, matched, spec.Sort)
		if spec.DedupeTurns {
			groups = collapseConsecutiveTurns(matched)
		} else {
			groups = singleTurnGroups(matched)
		}
	}
	return groups, allFields, nil
}

func safeSearchPushdown(reader values.GraphReader, paneTitles *paneTitleCache, lowerQuery string) string {
	if lowerQuery == "" || strings.Contains("pane", lowerQuery) {
		return ""
	}
	paneTitles.ensureAllLoaded(reader)
	if paneTitles.anyTitleContains(lowerQuery) {
		return ""
	}
	var terms []string
	for _, word := range strings.Fields(lowerQuery) {
		if isSafePushdownWord(word) {
			terms = append(terms, word)
		}
	}
	return strings.Join(terms, " ")
}

func isSafePushdownWord(w string) bool {
	if len(w) < 3 {
		return false
	}
	hasLetter := false
	for _, r := range w {
		switch {
		case r >= 'a' && r <= 'z':
			hasLetter = true
		case r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return hasLetter
}

func (s *Service) resolveTaggedTurnIDs(wanted map[string]bool) (map[string]bool, bool) {
	relReader, ok := s.reader.(relationEdgeReader)
	if !ok {
		return nil, false
	}
	tagSet, err := s.reader.Query(values.QuerySpec{Kind: tagKind})
	if err != nil {
		return nil, false
	}
	allowed := map[string]bool{}
	taggedPanes := map[string]bool{}
	paneQuerySet := map[string]bool{}
	for _, tag := range tagSet.Items() {
		if !tagMatchesWanted(tag, wanted) {
			continue
		}
		edges, err := relReader.Relations(tag.Ref())
		if err != nil {
			return nil, false
		}
		for _, edge := range edges {
			if edge.Target.ID == "" {
				continue
			}
			switch edge.Target.Kind {
			case turnKind:
				allowed[edge.Target.ID] = true
			case paneKind:
				taggedPanes[strings.ToLower(edge.Target.ID)] = true
				paneQuerySet[edge.Target.ID] = true
			}
		}
	}
	if len(taggedPanes) > 0 {
		var paneTurns []values.Record
		if len(paneQuerySet) <= maxMultiPanePushdown {
			items, _, qerr := s.queryTurnsByPanes(paneQuerySet)
			if qerr != nil {
				return nil, false
			}
			paneTurns = items
		} else {
			all, qerr := s.reader.Query(values.QuerySpec{Kind: turnKind})
			if qerr != nil {
				return nil, false
			}
			paneTurns = all.Items()
		}
		for _, rec := range paneTurns {
			if rec.Ref().ID == "" || strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
				continue
			}
			if pRef := turnPaneRef(rec); !pRef.IsZero() && taggedPanes[strings.ToLower(pRef.ID)] {
				allowed[rec.Ref().ID] = true
			}
		}
	}
	return allowed, true
}

func tagMatchesWanted(tag values.Record, wanted map[string]bool) bool {
	if tag.Kind() != tagKind {
		return false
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
	return false
}

func isFastPathUnfiltered(spec QueryFilterSpec) (desc bool, ok bool) {
	if spec.GroupByPane ||
		strings.TrimSpace(spec.Search) != "" ||
		hasNonEmpty(spec.Panes) ||
		hasNonEmpty(spec.Tasks) ||
		hasNonEmpty(spec.Tags) ||
		hasNonEmpty(spec.Harnesses) ||
		hasNonEmpty(spec.Statuses) {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(spec.Sort)) {
	case "", "createdat desc", "newest":
		return true, true
	case "createdat asc", "oldest":
		return false, true
	default:
		return false, false
	}
}

func hasNonEmpty(items []string) bool {
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			return true
		}
	}
	return false
}

func boundedDedupeFetchSize(page, pageSize int) int {
	if page <= 0 || pageSize <= 0 {
		return 0
	}
	if page == 1 {
		return min(max(pageSize*4, minDedupeFastFetch), page1DedupeMaxFetch)
	}
	need := page*pageSize + 1
	fetch := need * 3
	if fetch > maxDedupeFastFetch {
		return 0
	}
	return max(fetch, minDedupeFastFetch)
}

func buildDateRangeQuery(fromTime time.Time, hasFrom bool, toTime time.Time, hasTo bool) string {
	var parts []string
	if hasFrom {
		lo := fromTime.UTC().Truncate(time.Second)
		parts = append(parts, "createdAt>="+lo.Format(time.RFC3339))
	}
	if hasTo {
		hi := toTime.UTC()
		if hi.Nanosecond() > 0 {
			hi = hi.Truncate(time.Second).Add(time.Second)
		}
		parts = append(parts, "createdAt<="+hi.Format(time.RFC3339))
	}
	return strings.Join(parts, " ")
}

func filterCacheKey(spec QueryFilterSpec, now time.Time) string {
	var b strings.Builder
	writePart := func(label, val string) {
		b.WriteString(label)
		b.WriteByte('=')
		b.WriteString(val)
		b.WriteByte('\x00')
	}
	writeSet := func(label string, set map[string]bool) {
		if len(set) == 0 {
			return
		}
		keys := slices.Sorted(maps.Keys(set))
		writePart(label, strings.Join(keys, "\x1f"))
	}
	writePart("q", strings.ToLower(strings.TrimSpace(spec.Search)))
	writeSet("panes", normalizedIDSet(spec.Panes, paneKind))
	writeSet("tasks", normalizedIDSet(spec.Tasks, taskKind))
	writeSet("tags", normalizedLowerSet(spec.Tags))
	writeSet("harnesses", normalizedLowerSet(spec.Harnesses))
	writeSet("statuses", normalizedLowerSet(spec.Statuses))
	fromRaw := strings.ToLower(strings.TrimSpace(spec.FromDate))
	toRaw := strings.ToLower(strings.TrimSpace(spec.ToDate))
	writePart("from", fromRaw)
	writePart("to", toRaw)
	if fromRaw != "" || toRaw != "" {
		writePart("day", now.UTC().Format(time.DateOnly))
	}
	writePart("sort", strings.ToLower(strings.TrimSpace(spec.Sort)))
	if spec.DedupeTurns {
		writePart("dedupe", "1")
	}
	if spec.GroupByPane {
		writePart("groupByPane", "1")
		if len(spec.PaneTurnIndices) > 0 {
			var parts []string
			for _, k := range slices.Sorted(maps.Keys(spec.PaneTurnIndices)) {
				if idx := spec.PaneTurnIndices[k]; idx > 0 {
					parts = append(parts, strings.ToLower(strings.TrimSpace(k))+":"+itoaSimple(idx))
				}
			}
			if len(parts) > 0 {
				writePart("paneIdx", strings.Join(parts, ","))
			}
		}
	}
	return b.String()
}

func matchesTaskFilter(reader values.GraphReader, paneTitles *paneTitleCache, rec values.Record, wanted map[string]bool) bool {
	if taskRef := recordTaskRef(rec); !taskRef.IsZero() {
		if wanted[strings.ToLower(taskRef.ID)] {
			return true
		}
		if rootID := paneTitles.resolveRootTaskID(reader, taskRef.ID); rootID != "" && wanted[strings.ToLower(rootID)] {
			return true
		}
	}
	if paneTaskID := resolvePaneTaskID(reader, paneTitles, rec); paneTaskID != "" {
		if wanted[strings.ToLower(paneTaskID)] {
			return true
		}
		if rootID := paneTitles.resolveRootTaskID(reader, paneTaskID); rootID != "" && wanted[strings.ToLower(rootID)] {
			return true
		}
	}
	return false
}

func (s *Service) matchesTags(rec values.Record, wanted map[string]bool) bool {
	if s.matchesTagsRef(rec.Ref(), wanted) {
		return true
	}
	if paneRef := turnPaneRef(rec); !paneRef.IsZero() && s.matchesTagsRef(paneRef, wanted) {
		return true
	}
	return false
}

func (s *Service) matchesTagsRef(ref values.Ref, wanted map[string]bool) bool {
	tags, err := s.reader.Related(ref, tagKind)
	if err != nil {
		return false
	}
	for _, tag := range tags {
		if tagMatchesWanted(tag, wanted) {
			return true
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

func resolvePaneTaskID(reader values.GraphReader, cache *paneTitleCache, rec values.Record) string {
	paneRef := turnPaneRef(rec)
	if paneRef.IsZero() {
		return ""
	}
	if cache == nil {
		cache = newPaneTitleCache()
	}
	cache.ensureLoaded(reader, paneRef)
	return cache.taskIDOf(paneRef.ID)
}

func resolvePaneTitle(reader values.GraphReader, cache *paneTitleCache, rec values.Record) string {
	paneRef := turnPaneRef(rec)
	if paneRef.IsZero() {
		return fieldText(rec, values.TurnPaneTitleField)
	}
	if cache == nil {
		cache = newPaneTitleCache()
	}
	cache.ensureLoaded(reader, paneRef)
	if title := cache.titleOf(paneRef.ID); title != "" {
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
