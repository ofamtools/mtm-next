package promptfeed

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	turnKind     = "turn"
	paneKind     = "pane"
	taskKind     = "task"
	runKind      = "run"
	documentKind = "document"
	pageKind     = "ui.page"
	contextKind  = "context"
	decisionKind = "decision"
	questionKind = "question"
	tagKind      = "tag"
	relSpawnedBy = "spawnedBy"

	turnWindowPreSlack  = 2 * time.Second
	turnWindowPostSlack = 15 * time.Second
	dotPreviewMaxRunes  = 140
)

var (
	temporalDotKinds      = []string{runKind, documentKind, pageKind, contextKind, decisionKind, questionKind}
	temporalDotKindClause = "kind:" + strings.Join(temporalDotKinds, ",")
	fallbackDotHops       = []string{relSpawnedBy, runKind, paneKind, turnKind, documentKind, pageKind, contextKind, decisionKind, questionKind}
)

type relationEdgeReader interface {
	Relations(values.Ref) ([]values.RelativeRelation, error)
}

type timedCandidate struct {
	rec       values.Record
	createdAt time.Time
}

func newTimedCandidate(rec values.Record, createdAt time.Time) timedCandidate {
	return timedCandidate{rec: rec, createdAt: createdAt}
}

func (c timedCandidate) record() values.Record { return c.rec }

func (c timedCandidate) inWindow(start, end time.Time) bool {
	return !c.createdAt.Before(start) && !c.createdAt.After(end)
}

type dotIndex struct {
	reader      values.GraphReader
	windowQuery string
	hasWindow   bool
	pagePanes   map[string]bool
	pageTurns   map[string]bool
	loaded      bool
	byTurn      map[string][]values.Record
	byPane      map[string][]timedCandidate
}

func newWindowedDotIndex(reader values.GraphReader, pageGroups []turnGroup, now time.Time) *dotIndex {
	idx := &dotIndex{
		reader:    reader,
		pagePanes: map[string]bool{},
		pageTurns: map[string]bool{},
		byTurn:    map[string][]values.Record{},
		byPane:    map[string][]timedCandidate{},
	}
	var minStart, maxEnd time.Time
	hasWindow := false
	for _, group := range pageGroups {
		for _, rec := range group.memberRecords() {
			if ref := rec.Ref(); !ref.IsZero() {
				idx.pageTurns[ref.ID] = true
			}
			if pRef := turnPaneRef(rec); !pRef.IsZero() {
				idx.pagePanes[pRef.ID] = true
			}
		}
		start, end, ok := group.timeWindow(now)
		if !ok {
			continue
		}
		if !hasWindow {
			minStart, maxEnd, hasWindow = start, end, true
			continue
		}
		if start.Before(minStart) {
			minStart = start
		}
		if end.After(maxEnd) {
			maxEnd = end
		}
	}
	if hasWindow {
		idx.hasWindow = true
		idx.windowQuery = buildDateRangeQuery(minStart, true, maxEnd, true)
	}
	return idx
}

func (idx *dotIndex) ensureLoaded() {
	if idx == nil || idx.loaded || idx.reader == nil {
		return
	}
	idx.loaded = true
	// Skip temporal-window scans completely when no page turn has a timestamp window.
	if !idx.hasWindow {
		return
	}
	ingest := func(rec values.Record) {
		if rec.Ref().IsZero() || strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
			return
		}
		if rec.Kind() == runKind && !strings.EqualFold(fieldText(rec, "runKind"), "subagent") {
			return
		}
		if tRef := recordTurnRef(rec); !tRef.IsZero() {
			if len(idx.pageTurns) == 0 || idx.pageTurns[tRef.ID] {
				idx.byTurn[tRef.ID] = append(idx.byTurn[tRef.ID], rec)
			}
			return
		}
		if pRef := turnPaneRef(rec); !pRef.IsZero() {
			if len(idx.pagePanes) > 0 && !idx.pagePanes[pRef.ID] {
				return
			}
			if ts, ok := candidateTimestamp(rec); ok {
				idx.byPane[pRef.ID] = append(idx.byPane[pRef.ID], newTimedCandidate(rec, ts))
			}
		}
	}
	// On real SQLite readers (which implement Relations), issue ONE combined SQL-pushed
	// query across all 6 deliverable kinds instead of 6 separate SearchText roundtrips.
	if _, ok := idx.reader.(relationEdgeReader); ok {
		q := temporalDotKindClause + " " + idx.windowQuery
		if set, err := idx.reader.Query(values.QuerySpec{Kind: "", Query: q}); err == nil {
			for _, rec := range set.Items() {
				ingest(rec)
			}
			return
		}
	}
	for _, kind := range temporalDotKinds {
		set, err := idx.reader.Query(values.QuerySpec{Kind: kind, Query: idx.windowQuery})
		if err != nil {
			continue
		}
		for _, rec := range set.Items() {
			ingest(rec)
		}
	}
}

func (idx *dotIndex) candidatesForGroup(group turnGroup, now time.Time) []values.Record {
	if idx == nil {
		return nil
	}
	members := group.memberRecords()
	if len(members) == 0 {
		return nil
	}
	idx.ensureLoaded()
	var out []values.Record
	for _, rec := range members {
		if ref := rec.Ref(); !ref.IsZero() {
			if linked := idx.byTurn[ref.ID]; len(linked) > 0 {
				out = append(out, linked...)
			}
		}
	}
	ownPane := turnPaneRef(group.winnerRecord())
	if ownPane.IsZero() {
		return out
	}
	paneCandidates := idx.byPane[ownPane.ID]
	if len(paneCandidates) == 0 {
		return out
	}
	windowStart, windowEnd, ok := group.timeWindow(now)
	if !ok {
		return out
	}
	for _, cand := range paneCandidates {
		if cand.inWindow(windowStart, windowEnd) {
			out = append(out, cand.record())
		}
	}
	return out
}

func turnTemporalWindow(turnRec values.Record, now time.Time) (time.Time, time.Time, bool) {
	start, ok := turnWindowStart(turnRec)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	end := start
	if endedAt, hasEnd := parseTimestamp(fieldText(turnRec, "endedAt")); hasEnd {
		end = endedAt
	} else if strings.EqualFold(fieldText(turnRec, "turnStatus"), "running") {
		end = now.UTC()
	}
	if end.Before(start) {
		end = start
	}
	return start.Add(-turnWindowPreSlack), end.Add(turnWindowPostSlack), true
}

func turnWindowStart(rec values.Record) (time.Time, bool) {
	for _, field := range []string{"startedAt", "createdAt"} {
		if ts, ok := parseTimestamp(fieldText(rec, field)); ok {
			return ts, true
		}
	}
	return time.Time{}, false
}

func candidateTimestamp(rec values.Record) (time.Time, bool) {
	for _, field := range []string{"createdAt", "startedAt", "firstSeenAt"} {
		if ts, ok := parseTimestamp(fieldText(rec, field)); ok {
			return ts, true
		}
	}
	return time.Time{}, false
}

func (s *Service) withClock(fn func() time.Time) *Service {
	if s == nil || s.engine == nil {
		return nil
	}
	return &Service{engine: s.engine.withClock(fn)}
}

func (s *engine) withClock(fn func() time.Time) *engine {
	next := &engine{reader: s.reader, now: time.Now}
	if fn != nil {
		next.now = fn
	}
	return next
}

func (s *engine) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *engine) dotsForTurn(turnRef values.Ref) ([]values.TurnDot, error) {
	if s == nil || s.reader == nil || turnRef.IsZero() {
		return nil, nil
	}
	var turnRec values.Record
	if loaded, err := s.reader.Load(turnRef); err == nil {
		turnRec = loaded
	}
	group := newSingleTurnGroup(turnRec)
	if turnRec.Ref().IsZero() {
		group = newSingleTurnGroup(values.NewRecord(turnRef, values.Schema{Kind: turnKind}, nil, nil, nil))
	}
	idx := newWindowedDotIndex(s.reader, []turnGroup{group}, s.currentTime())
	dots, _, err := s.dotsAndTagsForGroup(group, idx, false)
	return dots, err
}

func (s *engine) dotsAndTagsForGroup(group turnGroup, idx *dotIndex, wantTags bool) ([]values.TurnDot, []string, error) {
	if s == nil || s.reader == nil {
		return nil, nil, nil
	}
	members := group.memberRecords()
	if len(members) == 0 {
		return nil, nil, nil
	}
	winner := group.winnerRecord()
	winnerRef := winner.Ref()
	if winnerRef.IsZero() {
		return nil, nil, nil
	}
	ownPane := turnPaneRef(winner)

	memberRefs := make(map[values.Ref]bool, len(members))
	seen := make(map[values.Ref]bool, len(members)+4)
	for _, m := range members {
		if ref := m.Ref(); !ref.IsZero() {
			memberRefs[ref] = true
			seen[ref] = true
		}
	}

	var candidates []values.Record
	var tagRecs []values.Record
	addRecs := func(recs []values.Record) {
		for _, rec := range recs {
			ref := rec.Ref()
			if ref.IsZero() || seen[ref] {
				continue
			}
			seen[ref] = true
			if rec.Kind() == tagKind {
				tagRecs = append(tagRecs, rec)
				continue
			}
			candidates = append(candidates, rec)
		}
	}

	var firstErr error
	var anyOK bool

	if relReader, ok := s.reader.(relationEdgeReader); ok {
		for _, m := range members {
			mRef := m.Ref()
			if mRef.IsZero() {
				continue
			}
			edges, err := relReader.Relations(mRef)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			anyOK = true
			for _, edge := range edges {
				target := edge.Target
				if target.IsZero() || seen[target] {
					continue
				}
				if target.Kind == paneKind && !ownPane.IsZero() && target.ID == ownPane.ID {
					seen[target] = true
					continue
				}
				if target.Kind == tagKind {
					if !wantTags {
						continue
					}
					seen[target] = true
					if loaded, lerr := s.reader.Load(target); lerr == nil && !loaded.Ref().IsZero() {
						tagRecs = append(tagRecs, loaded)
					}
					continue
				}
				if !isDotCandidateKind(target.Kind) {
					continue
				}
				seen[target] = true
				if loaded, lerr := s.reader.Load(target); lerr == nil && !loaded.Ref().IsZero() {
					candidates = append(candidates, loaded)
				}
			}
		}
	} else {
		for _, m := range members {
			mRef := m.Ref()
			if mRef.IsZero() {
				continue
			}
			sawTagFromEmpty := false
			linkedEmpty, emptyErr := s.reader.Related(mRef, "")
			if emptyErr == nil {
				anyOK = true
				for _, rec := range linkedEmpty {
					if rec.Kind() == tagKind {
						sawTagFromEmpty = true
					}
				}
				addRecs(linkedEmpty)
				if spawned, serr := s.reader.Related(mRef, relSpawnedBy); serr == nil {
					addRecs(spawned)
				}
			} else {
				if firstErr == nil {
					firstErr = emptyErr
				}
				for _, hop := range fallbackDotHops {
					linked, err := s.reader.Related(mRef, hop)
					if err != nil {
						if firstErr == nil {
							firstErr = err
						}
						continue
					}
					anyOK = true
					addRecs(linked)
				}
			}
			if wantTags && !sawTagFromEmpty {
				if tags, terr := s.reader.Related(mRef, tagKind); terr == nil {
					addRecs(tags)
				}
			}
		}
	}

	if !anyOK && firstErr != nil {
		return nil, nil, firstErr
	}

	if idx != nil {
		addRecs(idx.candidatesForGroup(group, s.currentTime()))
	}

	readDotSet := map[string]bool{}
	for _, m := range members {
		for _, id := range values.Args(m.Raw()).Strings("readDots") {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				readDotSet[trimmed] = true
			}
		}
	}

	dots := make([]values.TurnDot, 0, len(candidates))
	for _, rec := range candidates {
		if memberRefs[rec.Ref()] {
			continue
		}
		if dot, ok := classifyTurnDot(rec, winnerRef, ownPane); ok {
			dot.Read = readDotSet[dot.ID] || strings.EqualFold(fieldText(rec, "readStatus"), "read")
			dots = append(dots, dot)
		}
	}

	slices.SortStableFunc(dots, func(a, b values.TurnDot) int {
		if c := cmp.Compare(dotKindOrder(a.DotKind), dotKindOrder(b.DotKind)); c != 0 {
			return c
		}
		if c := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})

	if !wantTags {
		return dots, nil, nil
	}
	return dots, extractSortedTagLabels(tagRecs), nil
}

func isDotCandidateKind(kind string) bool {
	switch kind {
	case runKind, paneKind, turnKind, documentKind, pageKind, contextKind, decisionKind, questionKind:
		return true
	default:
		return false
	}
}

func extractSortedTagLabels(tags []values.Record) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag.Kind() != tagKind || strings.EqualFold(fieldText(tag, "archiveStatus"), "archived") {
			continue
		}
		label := firstNonEmpty(fieldText(tag, "title"), fieldText(tag, "name"), fieldText(tag, "slug"), tag.Ref().ID)
		key := strings.ToLower(label)
		if label == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, label)
	}
	slices.SortFunc(out, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return out
}

// HydrateTurn attaches resolved paneTitle, turnTags, and turnDots snapshots onto a projected turn record.
func (s *engine) hydrateTurn(rec values.Record) values.Record {
	_, _, paneTitles := s.cacheState()
	group := newSingleTurnGroup(rec)
	return s.hydrateGroupWithCaches(group, paneTitles, newWindowedDotIndex(s.reader, []turnGroup{group}, s.currentTime()))
}

func (s *engine) hydrateGroupWithCaches(group turnGroup, paneTitles *paneTitleCache, dotsIdx *dotIndex) values.Record {
	rec := group.winnerRecord()
	if s == nil || s.reader == nil || rec.Ref().IsZero() {
		return rec
	}
	raw := rec.Raw()
	if title := resolvePaneTitle(s.reader, paneTitles, rec); title != "" {
		raw[values.TurnPaneTitleField] = title
	}
	if rawSummary := fieldText(rec, "summary"); rawSummary != "" && sanitizeTurnSummary(rawSummary) == "" {
		raw["summary"] = ""
	}
	dots, tags, err := s.dotsAndTagsForGroup(group, dotsIdx, true)
	if err != nil || dots == nil {
		dots = []values.TurnDot{}
	}
	raw[values.TurnDotsField] = dots
	if tags == nil {
		tags = []string{}
	}
	raw[values.TurnTagsField] = tags
	if n := group.paneCount(); n > 0 {
		raw["paneTurnCount"] = n
		raw["paneTurnIndex"] = group.paneIndex()
	}
	return rec.WithProperties(raw)
}

func classifyTurnDot(rec values.Record, turnRef, ownPane values.Ref) (values.TurnDot, bool) {
	ref := rec.Ref()
	if ref.IsZero() || ref == turnRef {
		return values.TurnDot{}, false
	}
	if strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
		return values.TurnDot{}, false
	}

	switch rec.Kind() {
	case runKind:
		if !strings.EqualFold(fieldText(rec, "runKind"), "subagent") {
			return values.TurnDot{}, false
		}
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindSubagent,
			Icon:    "◆",
			Tone:    "accent",
			Label:   "Subagent",
			Title:   firstNonEmpty(fieldText(rec, "title"), fieldText(rec, "subagentId"), fieldText(rec, "command"), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "summary"), fieldText(rec, "prompt"), fieldText(rec, "output"), fieldText(rec, "command")),
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case paneKind:
		if !ownPane.IsZero() && ref.ID == ownPane.ID {
			return values.TurnDot{}, false
		}
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindSubagent,
			Icon:    "◆",
			Tone:    "accent",
			Label:   "Subagent",
			Title:   firstNonEmpty(fieldText(rec, "title"), fieldText(rec, "name"), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "summary"), fieldText(rec, "prompt"), fieldText(rec, "command")),
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case turnKind:
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindSubagent,
			Icon:    "◆",
			Tone:    "accent",
			Label:   "Subagent",
			Title:   firstNonEmpty(fieldText(rec, "title"), fieldText(rec, "prompt"), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, sanitizeTurnSummary(fieldText(rec, "summary")), fieldText(rec, "prompt"), fieldText(rec, "response")),
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case documentKind:
		path := firstNonEmpty(fieldText(rec, "filePath"), fieldText(rec, "path"))
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindDocument,
			Icon:    "D",
			Tone:    "success",
			Label:   "Document",
			Title:   firstNonEmpty(fieldText(rec, "title"), pathBase(path), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "summary"), fieldText(rec, "body"), path),
			Target:  firstNonEmpty(path, ref.String()),
			Path:    path,
			Ref:     ref,
			Actions: []string{"dot.open", "dot.reveal", "dot.copyTarget"},
		}, true

	case pageKind:
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindPage,
			Icon:    "◫",
			Tone:    "title",
			Label:   "Page",
			Title:   firstNonEmpty(fieldText(rec, "title"), fieldText(rec, "slug"), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "summary"), fieldText(rec, "markdown"), fieldText(rec, "body")),
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case contextKind:
		return classifyContextDot(rec)

	case decisionKind:
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindDecision,
			Icon:    "Q",
			Tone:    "warning",
			Label:   "Agent Question",
			Title:   firstNonEmpty(fieldText(rec, "prompt"), fieldText(rec, "title"), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "details"), fieldText(rec, "verdict"), fieldText(rec, "answer"), fieldText(rec, "prompt")),
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case questionKind:
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindQA,
			Icon:    "?",
			Tone:    "info",
			Label:   "My Question",
			Title:   firstNonEmpty(fieldText(rec, "prompt"), fieldText(rec, "title"), ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "answer"), fieldText(rec, "details"), fieldText(rec, "prompt")),
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true
	}

	return values.TurnDot{}, false
}

func classifyContextDot(rec values.Record) (values.TurnDot, bool) {
	ref := rec.Ref()
	ck := strings.ToLower(fieldText(rec, "contextKind"))
	switch ck {
	case "url", "pr", "gdoc", "sheet", "issue", "commit", "branch", "repo":
		u := firstNonEmpty(fieldText(rec, "value"), fieldText(rec, "url"), fieldText(rec, "target"))
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindLink,
			Icon:    "↗",
			Tone:    "info",
			Label:   "Link",
			Title:   firstNonEmpty(fieldText(rec, "title"), u, ref.ID),
			Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "notes"), u),
			Target:  firstNonEmpty(u, ref.String()),
			URL:     u,
			Ref:     ref,
			Actions: []string{"dot.openBrowser", "dot.copyTarget"},
		}, true

	case "file", "doc", "html", "image", "dir":
		return buildFileContextDot(rec), true

	case "code":
		if deliverable, ok := rec.Field("deliverable").AsBool(); ok && deliverable {
			return buildFileContextDot(rec), true
		}
		return values.TurnDot{}, false
	}
	return values.TurnDot{}, false
}

func buildFileContextDot(rec values.Record) values.TurnDot {
	ref := rec.Ref()
	path := firstNonEmpty(fieldText(rec, "value"), fieldText(rec, "path"), fieldText(rec, "filePath"))
	return values.TurnDot{
		ID:      ref.String(),
		DotKind: values.DotKindFile,
		Icon:    "◉",
		Tone:    "warning",
		Label:   "File",
		Title:   firstNonEmpty(fieldText(rec, "title"), pathBase(path), ref.ID),
		Preview: dotPreview(dotPreviewMaxRunes, fieldText(rec, "notes"), path),
		Target:  firstNonEmpty(path, ref.String()),
		Path:    path,
		Ref:     ref,
		Actions: []string{"dot.open", "dot.reveal", "dot.copyTarget"},
	}
}

func dotPreview(maxRunes int, vals ...string) string {
	raw := firstNonEmpty(vals...)
	if raw == "" {
		return ""
	}
	compact := strings.Join(strings.Fields(raw), " ")
	runes := []rune(compact)
	if maxRunes > 1 && len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return compact
}

func dotKindOrder(kind string) int {
	switch kind {
	case values.DotKindSubagent:
		return 0
	case values.DotKindDocument:
		return 1
	case values.DotKindPage:
		return 2
	case values.DotKindLink:
		return 3
	case values.DotKindFile:
		return 4
	case values.DotKindDecision:
		return 5
	case values.DotKindQA:
		return 6
	default:
		return 7
	}
}

func fieldText(rec values.Record, name string) string {
	return strings.TrimSpace(rec.Field(name).DisplayText())
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func pathBase(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	base := filepath.Base(p)
	if base == "." || base == string(filepath.Separator) {
		return p
	}
	return base
}
