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
	runKind      = "run"
	documentKind = "document"
	pageKind     = "ui.page"
	contextKind  = "context"
	decisionKind = "decision"
	questionKind = "question"
	tagKind      = "tag"
	relSpawnedBy = "spawnedBy"
)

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
	var ownPane values.Ref
	if turnRec, err := s.reader.Load(turnRef); err == nil {
		ownPane = turnPaneRef(turnRec)
	}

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

	spawned, err := s.reader.Related(turnRef, relSpawnedBy)
	if err != nil {
		return nil, err
	}
	add(spawned)

	for _, hop := range []string{"", runKind, documentKind, pageKind, contextKind, decisionKind, questionKind} {
		if linked, rerr := s.reader.Related(turnRef, hop); rerr == nil {
			add(linked)
		}
	}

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

// HydrateTurn attaches resolved paneTitle and turnDots snapshots onto a projected turn record.
func (s *Service) HydrateTurn(rec values.Record) values.Record {
	return s.hydrateTurnWithCache(rec, newPaneTitleCache())
}

func (s *Service) hydrateTurnWithCache(rec values.Record, paneTitles *paneTitleCache) values.Record {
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
	dots, err := s.DotsForTurn(rec.Ref())
	if err != nil || dots == nil {
		dots = []values.TurnDot{}
	}
	raw[values.TurnDotsField] = dots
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
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case paneKind:
		if !ownPane.IsZero() && ref == ownPane {
			return values.TurnDot{}, false
		}
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindSubagent,
			Icon:    "◆",
			Tone:    "accent",
			Label:   "Subagent",
			Title:   firstNonEmpty(fieldText(rec, "title"), fieldText(rec, "name"), ref.ID),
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
			Target:  ref.String(),
			Ref:     ref,
			Actions: []string{"dot.open", "dot.copyTarget"},
		}, true

	case documentKind:
		path := firstNonEmpty(fieldText(rec, "filePath"), fieldText(rec, "path"))
		return values.TurnDot{
			ID:      ref.String(),
			DotKind: values.DotKindDocument,
			Icon:    "▤",
			Tone:    "success",
			Label:   "Document",
			Title:   firstNonEmpty(fieldText(rec, "title"), pathBase(path), ref.ID),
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
			Icon:    "◇",
			Tone:    "warning",
			Label:   "Decision",
			Title:   firstNonEmpty(fieldText(rec, "prompt"), fieldText(rec, "title"), ref.ID),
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
			Label:   "Q&A",
			Title:   firstNonEmpty(fieldText(rec, "prompt"), fieldText(rec, "title"), ref.ID),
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
		Target:  firstNonEmpty(path, ref.String()),
		Path:    path,
		Ref:     ref,
		Actions: []string{"dot.open", "dot.reveal", "dot.copyTarget"},
	}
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
