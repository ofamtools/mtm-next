// Package promptfeed provides turn-feed filtering, pagination, and deliverable dot classification.
package promptfeed

import (
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	maxFilteredCacheEntries = 16
	maxCountCacheEntries    = 32
	dedupeMaxGap            = 30 * time.Minute
)

type filteredCacheEntry struct {
	groups []turnGroup
	fields []values.Field
}

func newFilteredCacheEntry(groups []turnGroup, fields []values.Field) filteredCacheEntry {
	return filteredCacheEntry{groups: groups, fields: fields}
}

func (e filteredCacheEntry) turnGroups() []turnGroup   { return e.groups }
func (e filteredCacheEntry) allFields() []values.Field { return e.fields }

// Service queries turns for the Prompt Feed and lazily hydrates pane titles and deliverable dots.
type Service struct {
	engine *engine
}

type engine struct {
	reader            values.GraphReader
	now               func() time.Time
	mu                sync.Mutex
	cacheRev          int64
	paneCache         *paneTitleCache
	filteredCache     map[string]filteredCacheEntry
	countCache        map[string]int
	filterCache       map[string][]values.Record
	activePanesCache  []values.Record
	activePanesLoaded bool
}

// New constructs a Prompt Feed Service over a GraphReader.
func New(reader values.GraphReader) *Service {
	return &Service{engine: &engine{reader: reader, now: time.Now}}
}

// NewService constructs a Prompt Feed Service over a GraphReader.
func NewService(reader values.GraphReader) *Service {
	return New(reader)
}

// CountTurns returns total matching turns/cards, total pages, and clamped page number.
func (s *Service) CountTurns(spec QueryFilterSpec) (int, int, int, error) {
	if s == nil || s.engine == nil {
		return 0, 1, 1, nil
	}
	return s.engine.countTurns(spec)
}

// QueryTurns queries, filters, groups, paginates, and hydrates turns for the Prompt Feed.
func (s *Service) QueryTurns(spec QueryFilterSpec) (values.RecordSet, error) {
	if s == nil || s.engine == nil {
		return values.RecordSet{}, nil
	}
	return s.engine.queryTurns(spec)
}

// DotsForTurn classifies linked subagents and user-facing deliverables attached to turnRef.
func (s *Service) DotsForTurn(turnRef values.Ref) ([]values.TurnDot, error) {
	if s == nil || s.engine == nil {
		return nil, nil
	}
	return s.engine.dotsForTurn(turnRef)
}

// HydrateTurn attaches resolved pane title, tags, and classified deliverable dots to rec.
func (s *Service) HydrateTurn(rec values.Record) values.Record {
	if s == nil || s.engine == nil {
		return rec
	}
	return s.engine.hydrateTurn(rec)
}

// PaneTurnAt hydrates the turn at offset (0 = newest) for paneID using spec's active filters.
func (s *Service) PaneTurnAt(spec QueryFilterSpec, paneID string, offset int) (values.Record, int, int, bool) {
	if s == nil || s.engine == nil {
		return values.Record{}, 0, 0, false
	}
	return s.engine.paneTurnAt(spec, paneID, offset)
}

// ActivePanes returns only panes with at least one non-archived turn, sorted most recent first.
func (s *Service) ActivePanes() ([]values.Record, error) {
	if s == nil || s.engine == nil {
		return nil, nil
	}
	return s.engine.activePanes()
}

// ActiveRootTasks returns distinct non-archived root tasks referenced by active turns.
func (s *Service) ActiveRootTasks() ([]values.Record, error) {
	if s == nil || s.engine == nil {
		return nil, nil
	}
	return s.engine.activeRootTasks()
}

// ActiveTags returns non-archived tags related to at least one turn or pane.
func (s *Service) ActiveTags() ([]values.Record, error) {
	if s == nil || s.engine == nil {
		return nil, nil
	}
	return s.engine.activeTags()
}

// ActiveHarnesses returns distinct harnesses present on non-archived turns.
func (s *Service) ActiveHarnesses() ([]values.Record, error) {
	if s == nil || s.engine == nil {
		return nil, nil
	}
	return s.engine.activeHarnesses()
}

// ActiveStatuses returns distinct turn statuses present on non-archived turns.
func (s *Service) ActiveStatuses() ([]values.Record, error) {
	if s == nil || s.engine == nil {
		return nil, nil
	}
	return s.engine.activeStatuses()
}

func (s *engine) cacheState() (int64, bool, *paneTitleCache) {
	if s == nil || s.reader == nil {
		return 0, false, newPaneTitleCache()
	}
	rev := s.reader.Rev()
	if rev == 0 {
		return 0, false, newPaneTitleCache()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev || s.paneCache == nil {
		s.cacheRev = rev
		s.paneCache = newPaneTitleCache()
		s.filteredCache = map[string]filteredCacheEntry{}
		s.countCache = map[string]int{}
		s.filterCache = map[string][]values.Record{}
		s.activePanesCache = nil
		s.activePanesLoaded = false
	}
	return rev, true, s.paneCache
}

func (s *engine) cachedFiltered(rev int64, key string) (filteredCacheEntry, bool) {
	if s == nil || rev == 0 {
		return filteredCacheEntry{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev || s.filteredCache == nil {
		return filteredCacheEntry{}, false
	}
	entry, ok := s.filteredCache[key]
	return entry, ok
}

func (s *engine) putFiltered(rev int64, key string, entry filteredCacheEntry) {
	if s == nil || rev == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev {
		return
	}
	if s.filteredCache == nil || len(s.filteredCache) >= maxFilteredCacheEntries {
		s.filteredCache = map[string]filteredCacheEntry{}
	}
	s.filteredCache[key] = entry
	if s.countCache == nil || len(s.countCache) >= maxCountCacheEntries {
		s.countCache = map[string]int{}
	}
	s.countCache[key] = len(entry.turnGroups())
}

func (s *engine) cachedCount(rev int64, key string) (int, bool) {
	if s == nil || rev == 0 {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev || s.countCache == nil {
		return 0, false
	}
	n, ok := s.countCache[key]
	return n, ok
}

func (s *engine) putCount(rev int64, key string, total int) {
	if s == nil || rev == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev {
		return
	}
	if s.countCache == nil || len(s.countCache) >= maxCountCacheEntries {
		s.countCache = map[string]int{}
	}
	s.countCache[key] = total
}

func (s *engine) cachedActivePanes(rev int64) ([]values.Record, bool) {
	if s == nil || rev == 0 {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev || !s.activePanesLoaded {
		return nil, false
	}
	return slices.Clone(s.activePanesCache), true
}

func (s *engine) putActivePanes(rev int64, panes []values.Record) {
	if s == nil || rev == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev {
		return
	}
	s.activePanesCache = slices.Clone(panes)
	s.activePanesLoaded = true
}

func (s *engine) cachedFilterList(rev int64, key string) ([]values.Record, bool) {
	if s == nil || rev == 0 {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev || s.filterCache == nil {
		return nil, false
	}
	rows, ok := s.filterCache[key]
	if !ok {
		return nil, false
	}
	return slices.Clone(rows), true
}

func (s *engine) putFilterList(rev int64, key string, rows []values.Record) {
	if s == nil || rev == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cacheRev != rev {
		return
	}
	if s.filterCache == nil {
		s.filterCache = map[string][]values.Record{}
	}
	s.filterCache[key] = slices.Clone(rows)
}

type turnGroup struct {
	winner        values.Record
	members       []values.Record
	paneTurnCount int
	paneTurnIndex int
	sortAnchor    values.Record
}

func newSingleTurnGroup(rec values.Record) turnGroup {
	return turnGroup{winner: rec, members: []values.Record{rec}}
}

func newTurnGroup(winner values.Record, members []values.Record) turnGroup {
	return turnGroup{winner: winner, members: members}
}

func (g turnGroup) winnerRecord() values.Record    { return g.winner }
func (g turnGroup) memberRecords() []values.Record { return g.members }
func (g turnGroup) paneCount() int                 { return g.paneTurnCount }
func (g turnGroup) paneIndex() int                 { return g.paneTurnIndex }

func (g turnGroup) sortRecord() values.Record {
	if !g.sortAnchor.Ref().IsZero() {
		return g.sortAnchor
	}
	return g.winner
}

func (g turnGroup) withPaneCount(n int) turnGroup {
	g.paneTurnCount = n
	return g
}

func (g turnGroup) withPanePaging(index, count int, anchor values.Record) turnGroup {
	g.paneTurnIndex = index
	g.paneTurnCount = count
	g.sortAnchor = anchor
	return g
}

func (g turnGroup) timeWindow(now time.Time) (time.Time, time.Time, bool) {
	var minStart, maxEnd time.Time
	hasAny := false
	for _, rec := range g.members {
		start, end, ok := turnTemporalWindow(rec, now)
		if !ok {
			continue
		}
		if !hasAny {
			minStart, maxEnd, hasAny = start, end, true
			continue
		}
		if start.Before(minStart) {
			minStart = start
		}
		if end.After(maxEnd) {
			maxEnd = end
		}
	}
	return minStart, maxEnd, hasAny
}

func singleTurnGroups(recs []values.Record) []turnGroup {
	if len(recs) == 0 {
		return nil
	}
	out := make([]turnGroup, len(recs))
	for i, rec := range recs {
		out[i] = newSingleTurnGroup(rec)
	}
	return out
}

func collapseConsecutiveTurns(rows []values.Record) []turnGroup {
	if len(rows) == 0 {
		return nil
	}
	groups := make([]turnGroup, 0, len(rows))
	var curKey string
	var curMembers []values.Record
	var curWinner values.Record
	var prevRec values.Record

	flush := func() {
		if len(curMembers) == 0 {
			return
		}
		groups = append(groups, newTurnGroup(curWinner, curMembers))
		curKey = ""
		curMembers = nil
	}

	for _, rec := range rows {
		key := turnDedupeKey(rec)
		if key != "" && curKey == key && len(curMembers) > 0 && turnsWithinDedupeGap(prevRec, rec) {
			curMembers = append(curMembers, rec)
			if preferDedupeWinner(rec, curWinner) {
				curWinner = rec
			}
			prevRec = rec
			continue
		}
		flush()
		curKey = key
		curMembers = []values.Record{rec}
		curWinner = rec
		prevRec = rec
	}
	flush()
	return groups
}

func turnDedupeKey(rec values.Record) string {
	paneID := strings.ToLower(strings.TrimSpace(turnPaneRef(rec).ID))
	prompt := strings.TrimSpace(fieldText(rec, "prompt"))
	if paneID == "" || prompt == "" {
		return ""
	}
	return paneID + "\x00" + prompt
}

func turnsWithinDedupeGap(a, b values.Record) bool {
	sa, ea, oka := turnRawBounds(a)
	sb, eb, okb := turnRawBounds(b)
	if !oka || !okb {
		return true
	}
	if sa.After(sb) {
		sa, ea, sb, eb = sb, eb, sa, ea
	}
	return sb.Sub(ea) <= dedupeMaxGap
}

func turnRawBounds(rec values.Record) (start, end time.Time, ok bool) {
	start, ok = turnWindowStart(rec)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	end = start
	if endedAt, hasEnd := parseTimestamp(fieldText(rec, "endedAt")); hasEnd && !endedAt.Before(start) {
		end = endedAt
	}
	return start, end, true
}

// preferDedupeWinner reports whether candidate should beat current inside a collapsed duplicate group.
// Priority: non-empty response > done over interrupted > newest timestamp.
func preferDedupeWinner(candidate, current values.Record) bool {
	candResp := strings.TrimSpace(fieldText(candidate, "response")) != ""
	currResp := strings.TrimSpace(fieldText(current, "response")) != ""
	if candResp != currResp {
		return candResp
	}
	candRank := turnStatusDedupeRank(fieldText(candidate, "turnStatus"))
	currRank := turnStatusDedupeRank(fieldText(current, "turnStatus"))
	if candRank != currRank {
		return candRank > currRank
	}
	return compareTurnTime(candidate, current, true) < 0
}

func turnStatusDedupeRank(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "done":
		return 4
	case "needs_input":
		return 3
	case "running":
		return 2
	case "interrupted":
		return 1
	default:
		return 0
	}
}

type paneTitleCache struct {
	mu          sync.Mutex
	titles      map[string]string
	taskIDs     map[string]string
	rootTaskIDs map[string]string
	loaded      map[string]bool
	queriedAll  bool
}

func newPaneTitleCache() *paneTitleCache {
	return &paneTitleCache{
		titles:      map[string]string{},
		taskIDs:     map[string]string{},
		rootTaskIDs: map[string]string{},
		loaded:      map[string]bool{},
	}
}

func (c *paneTitleCache) loadAllPanes(reader values.GraphReader) {
	set, err := reader.Query(values.QuerySpec{Kind: paneKind, IncludeArchived: true})
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, paneRec := range set.Items() {
		id := paneRec.Ref().ID
		if id == "" {
			continue
		}
		c.loaded[id] = true
		if t := firstNonEmpty(fieldText(paneRec, "title"), fieldText(paneRec, "name")); t != "" && t != id {
			c.titles[id] = t
		}
		if tRef := recordTaskRef(paneRec); !tRef.IsZero() {
			c.taskIDs[id] = tRef.ID
		}
	}
}

func (c *paneTitleCache) ensureLoaded(reader values.GraphReader, paneRef values.Ref) {
	if paneRef.IsZero() || c == nil {
		return
	}
	c.mu.Lock()
	if c.loaded[paneRef.ID] {
		c.mu.Unlock()
		return
	}
	c.loaded[paneRef.ID] = true
	c.mu.Unlock()

	if reader == nil {
		return
	}

	foundPane := false
	var loadedTitle, loadedTaskID string
	if paneRec, err := reader.Load(paneRef); err == nil && !paneRec.Ref().IsZero() {
		foundPane = true
		title := firstNonEmpty(fieldText(paneRec, "title"), fieldText(paneRec, "name"))
		if title != "" && title != paneRef.ID {
			loadedTitle = title
		}
		if tRef := recordTaskRef(paneRec); !tRef.IsZero() {
			loadedTaskID = tRef.ID
		}
	}

	c.mu.Lock()
	if loadedTitle != "" {
		c.titles[paneRef.ID] = loadedTitle
	}
	if loadedTaskID != "" {
		c.taskIDs[paneRef.ID] = loadedTaskID
	}
	needArchived := (!foundPane || c.titles[paneRef.ID] == "") && !c.queriedAll
	if needArchived {
		c.queriedAll = true
	}
	c.mu.Unlock()

	if needArchived {
		c.loadAllPanes(reader)
	}
}

func (c *paneTitleCache) ensureAllLoaded(reader values.GraphReader) {
	if c == nil || reader == nil {
		return
	}
	c.mu.Lock()
	if c.queriedAll {
		c.mu.Unlock()
		return
	}
	c.queriedAll = true
	c.mu.Unlock()
	c.loadAllPanes(reader)
}

func (c *paneTitleCache) anyTitleContains(lowerQuery string) bool {
	if c == nil || lowerQuery == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, title := range c.titles {
		if strings.Contains(strings.ToLower(title), lowerQuery) || strings.Contains(strings.ToLower(id), lowerQuery) {
			return true
		}
	}
	return false
}

func (c *paneTitleCache) titleOf(paneID string) string {
	if c == nil || paneID == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.titles[paneID]
}

func (c *paneTitleCache) taskIDOf(paneID string) string {
	if c == nil || paneID == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.taskIDs[paneID]
}

func (c *paneTitleCache) resolveRootTaskID(reader values.GraphReader, taskID string) string {
	id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(taskID), taskKind+":"))
	if id == "" {
		return ""
	}
	if c == nil {
		c = newPaneTitleCache()
	}
	c.mu.Lock()
	if root, ok := c.rootTaskIDs[id]; ok {
		c.mu.Unlock()
		return root
	}
	c.mu.Unlock()

	if reader == nil {
		return id
	}

	curID := id
	rootID := id
	visited := map[string]bool{}
	var chain []string
	for curID != "" {
		if visited[curID] {
			break
		}
		visited[curID] = true
		chain = append(chain, curID)

		c.mu.Lock()
		cachedRoot, hit := c.rootTaskIDs[curID]
		c.mu.Unlock()
		if hit {
			rootID = cachedRoot
			break
		}

		rec, err := reader.Load(values.Ref{Kind: taskKind, ID: curID})
		if err != nil || rec.Ref().IsZero() {
			rootID = curID
			break
		}
		parentRef := recordRef(rec, "parent", taskKind)
		parentID := strings.TrimSpace(parentRef.ID)
		if parentRef.IsZero() || parentID == "" || parentID == curID || visited[parentID] {
			rootID = curID
			break
		}
		curID = parentID
		rootID = curID
	}

	c.mu.Lock()
	for _, seenID := range chain {
		c.rootTaskIDs[seenID] = rootID
	}
	c.mu.Unlock()
	return rootID
}
