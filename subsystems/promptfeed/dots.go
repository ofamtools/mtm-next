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
	reader values.GraphReader
	loaded bool
	byTurn map[string][]values.Record
	byPane map[string][]timedCandidate
}

func newDotIndex(reader values.GraphReader) *dotIndex {
	return &dotIndex{
		reader: reader,
		byTurn: map[string][]values.Record{},
		byPane: map[string][]timedCandidate{},
	}
}

func (idx *dotIndex) ensureLoaded() {
	if idx == nil || idx.loaded || idx.reader == nil {
		return
	}
	idx.loaded = true
	for _, kind := range []string{runKind, documentKind, pageKind, contextKind, decisionKind, questionKind} {
		set, err := idx.reader.Query(values.QuerySpec{Kind: kind})
		if err != nil {
			continue
		}
		for _, rec := range set.Items() {
			if rec.Ref().IsZero() || strings.EqualFold(fieldText(rec, "archiveStatus"), "archived") {
				continue
			}
			if tRef := recordTurnRef(rec); !tRef.IsZero() {
				idx.byTurn[tRef.ID] = append(idx.byTurn[tRef.ID], rec)
				continue
			}
			if pRef := turnPaneRef(rec); !pRef.IsZero() {
				if ts, ok := candidateTimestamp(rec); ok {
					idx.byPane[pRef.ID] = append(idx.byPane[pRef.ID], newTimedCandidate(rec, ts))
				}
			}
		}
	}
}

func (idx *dotIndex) candidatesForTurn(turnRef values.Ref, turnRec values.Record, now time.Time) []values.Record {
	if idx == nil || turnRef.IsZero() {
		return nil
	}
	idx.ensureLoaded()
	var out []values.Record
	if linked := idx.byTurn[turnRef.ID]; len(linked) > 0 {
		out = append(out, linked...)
	}
	ownPane := turnPaneRef(turnRec)
	if ownPane.IsZero() {
		return out
	}
	paneCandidates := idx.byPane[ownPane.ID]
	if len(paneCandidates) == 0 {
		return out
	}
	windowStart, windowEnd, ok := turnTemporalWindow(turnRec, now)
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
	if s == nil {
		return nil
	}
	next := &Service{reader: s.reader, now: fn}
	if next.now == nil {
		next.now = time.Now
	}
	return next
}

func (s *Service) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

// DotsForTurn classifies linked subagents and user-facing deliverables attached to turnRef.
func (s *Service) DotsForTurn(turnRef values.Ref) ([]values.TurnDot, error) {
	if s == nil || s.reader == nil || turnRef.IsZero() {
		return nil, nil
	}
	return s.dotsForTurnWithIndex(turnRef, values.Record{}, newDotIndex(s.reader))
}

func (s *Service) dotsForTurnWithIndex(turnRef values.Ref, turnRec values.Record, idx *dotIndex) ([]values.TurnDot, error) {
	if s == nil || s.reader == nil || turnRef.IsZero() {
		return nil, nil
	}
	if turnRec.Ref().IsZero() {
		if loaded, err := s.reader.Load(turnRef); err == nil {
			turnRec = loaded
		}
	}
	ownPane := turnPaneRef(turnRec)

	seen := map[values.Ref]bool{turnRef: true}
	var candidates []values.Record
	add := func(recs []values.Record) {
		for _, rec := range recs {
			ref := rec.Ref()
			if ref.IsZero() || seen[ref] {
				continue
			}
			seen[ref] = true
			candidates = append(candidates, rec)
		}
	}

	var firstErr error
	var anyOK bool
	for _, hop := range []string{"", relSpawnedBy, runKind, paneKind, turnKind, documentKind, pageKind, contextKind, decisionKind, questionKind} {
		linked, err := s.reader.Related(turnRef, hop)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		anyOK = true
		add(linked)
	}
	if !anyOK && firstErr != nil {
		return nil, firstErr
	}

	if idx == nil {
		idx = newDotIndex(s.reader)
	}
	add(idx.candidatesForTurn(turnRef, turnRec, s.currentTime()))

	dots := make([]values.TurnDot, 0, len(candidates))
	for _, rec := range candidates {
		if dot, ok := classifyTurnDot(rec, turnRef, ownPane); ok {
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
	return dots, nil
}

func (s *Service) tagsForTurn(turnRef values.Ref) []string {
	if s == nil || s.reader == nil || turnRef.IsZero() {
		return nil
	}
	tags, err := s.reader.Related(turnRef, tagKind)
	if err != nil || len(tags) == 0 {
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
func (s *Service) HydrateTurn(rec values.Record) values.Record {
	return s.hydrateTurnWithCaches(rec, newPaneTitleCache(), newDotIndex(s.reader))
}

func (s *Service) hydrateTurnWithCaches(rec values.Record, paneTitles *paneTitleCache, dotsIdx *dotIndex) values.Record {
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
	dots, err := s.dotsForTurnWithIndex(rec.Ref(), rec, dotsIdx)
	if err != nil || dots == nil {
		dots = []values.TurnDot{}
	}
	raw[values.TurnDotsField] = dots
	tags := s.tagsForTurn(rec.Ref())
	if tags == nil {
		tags = []string{}
	}
	raw[values.TurnTagsField] = tags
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
