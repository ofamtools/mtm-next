package journey

import (
	"slices"
	"strings"
)

// Live capture limits: a session is a design journey when at least this
// many distinct user turns carry a pivot or design marker.
const (
	LiveMinTurns       = 3
	LiveMinSignalTurns = 3
)

// TermCount is one marker and how often it was said.
type TermCount struct {
	term string
	hits int
}

// Term is the marker, lowercased with its spaces collapsed.
func (t TermCount) Term() string { return t.term }

// Hits is how often it was said.
func (t TermCount) Hits() int { return t.hits }

// Analysis is the score of one session, the Python miner's numbers.
type Analysis struct {
	session     Session
	weights     [3]int // pivot, design, signal turn
	pivotHits   int
	designHits  int
	signalTurns int
	pivotTerms  []TermCount
	designTerms []TermCount
	snippets    []string
	turnSignals []turnSignal
	themes      []string
	title       string
}

// turnSignal is what one turn said, by turn order.
type turnSignal struct{ pivot, design int }

// Session is the analysed session.
func (a Analysis) Session() Session { return a.session }

// PivotHits counts pivot markers over all user turns.
func (a Analysis) PivotHits() int { return a.pivotHits }

// DesignHits counts design markers over all user turns.
func (a Analysis) DesignHits() int { return a.designHits }

// SignalTurns counts the distinct user turns with any marker.
func (a Analysis) SignalTurns() int { return a.signalTurns }

// UserTurns counts the cleaned user turns.
func (a Analysis) UserTurns() int { return len(a.session.turns) }

// Score is pivot×3 + design×2 + signal turns×2 (weights from signals.json).
func (a Analysis) Score() int {
	return a.pivotHits*a.weights[0] + a.designHits*a.weights[1] + a.signalTurns*a.weights[2]
}

// Qualifies reports whether the session clears both limits. Live capture
// and the retroactive miner pass their own limits.
func (a Analysis) Qualifies(minTurns, minSignalTurns int) bool {
	return a.UserTurns() >= minTurns && a.signalTurns >= minSignalTurns
}

// PivotTerms are the most said pivot markers, most first; ties keep the
// order they were first said in.
func (a Analysis) PivotTerms() []TermCount { return slices.Clone(a.pivotTerms) }

// DesignTerms are the most said design markers, as PivotTerms.
func (a Analysis) DesignTerms() []TermCount { return slices.Clone(a.designTerms) }

// Snippets are up to five scrubbed one-line excerpts, pivot turns first.
func (a Analysis) Snippets() []string { return slices.Clone(a.snippets) }

// Themes are the names of the theme clusters the snippets and design
// markers fall in, in signals.json order.
func (a Analysis) Themes() []string { return slices.Clone(a.themes) }

// Title is "Design journey: " and the first signal turn, cut short.
func (a Analysis) Title() string { return a.title }

// TurnSignals is the pivot and design hit count of the turn of the given
// order.
func (a Analysis) TurnSignals(order int) (pivot, design int) {
	if order < 0 || order >= len(a.turnSignals) {
		return 0, 0
	}
	return a.turnSignals[order].pivot, a.turnSignals[order].design
}

// Analyze scores a session as the Python miner's analyze_session does.
func Analyze(session Session, signals *Signals) Analysis {
	if signals == nil {
		signals = DefaultSignals()
	}
	a := Analysis{
		session:     session,
		weights:     [3]int{signals.pivot.weight, signals.design.weight, signals.signalTurnWeight},
		turnSignals: make([]turnSignal, len(session.turns)),
	}
	pivotTerms, designTerms := termCounter{}, termCounter{}
	type scored struct {
		hasPivot, rank, idx int
		snippet             string
	}
	var ranked []scored
	firstSignal := ""
	for idx, turn := range session.turns {
		pivots, designs := signals.pivot.find(turn.text), signals.design.find(turn.text)
		a.turnSignals[idx] = turnSignal{pivot: len(pivots), design: len(designs)}
		if len(pivots) == 0 && len(designs) == 0 {
			continue
		}
		if firstSignal == "" {
			firstSignal = turn.text
		}
		a.signalTurns++
		a.pivotHits += len(pivots)
		a.designHits += len(designs)
		for _, h := range pivots {
			pivotTerms.add(normalizeMarker(h.text))
		}
		for _, h := range designs {
			designTerms.add(normalizeMarker(h.text))
		}
		hasPivot := 0
		if len(pivots) > 0 {
			hasPivot = 1
		}
		rank := len(pivots)*signals.pivot.rankWeight + len(designs)*signals.design.rankWeight
		ranked = append(ranked, scored{hasPivot: hasPivot, rank: rank, idx: idx, snippet: signals.snippetOf(turn.text)})
	}
	slices.SortStableFunc(ranked, func(x, y scored) int {
		if x.hasPivot != y.hasPivot {
			return y.hasPivot - x.hasPivot
		}
		if x.rank != y.rank {
			return y.rank - x.rank
		}
		return x.idx - y.idx
	})
	seen := map[string]bool{}
	for _, r := range ranked {
		key := strings.ToLower(runePrefix(r.snippet, signals.snippet.DedupeKey))
		if seen[key] {
			continue
		}
		seen[key] = true
		a.snippets = append(a.snippets, r.snippet)
		if len(a.snippets) >= signals.snippet.Max {
			break
		}
	}
	a.pivotTerms = pivotTerms.top(signals.topTerms)
	a.designTerms = designTerms.top(signals.topTerms)
	joined := strings.Join(a.snippets, " ") + " "
	designKeys := make([]string, len(a.designTerms))
	for i, t := range a.designTerms {
		designKeys[i] = t.term
	}
	joined += strings.Join(designKeys, " ")
	for _, th := range signals.themes {
		if _, ok := th.terms.search(joined); ok {
			a.themes = append(a.themes, th.name)
		}
	}
	if firstSignal != "" {
		a.title = "Design journey: " + cutRunes(signals.Scrub(pyCollapse(firstSignal)), signals.titleMax)
	}
	return a
}

// snippetOf is the Python miner's make_snippet: one scrubbed line, cut to
// maxLen code points around the first marker.
func (s *Signals) snippetOf(text string) string {
	single := s.Scrub(pyCollapse(text))
	runes := []rune(single)
	maxLen := s.snippet.MaxLen
	if len(runes) <= maxLen {
		return single
	}
	h, ok := s.pivot.search(single)
	if !ok {
		h, ok = s.design.search(single)
	}
	if !ok {
		return string(pyRStripRunes(runes[:maxLen-1])) + "…"
	}
	hitStart := len([]rune(single[:h.start]))
	start := max(0, hitStart-s.snippet.Lead)
	if start > 0 {
		// single.find(" ", start, start + snap), kept only before the hit.
		limit := min(len(runes), start+s.snippet.Snap)
		for i := start; i < limit; i++ {
			if runes[i] == ' ' {
				if i < hitStart {
					start = i + 1
				}
				break
			}
		}
	}
	trim := 1
	if start > 0 {
		trim = 2
	}
	end := start + (maxLen - trim)
	piece := pyRStripRunes(runes[start:min(end, len(runes))])
	if start > 0 {
		piece = append([]rune("…"), piece...)
	}
	if end < len(runes) {
		piece = append(piece, '…')
	}
	if len(piece) > maxLen {
		piece = piece[:maxLen]
	}
	return string(piece)
}

func pyRStripRunes(r []rune) []rune {
	end := len(r)
	for end > 0 && pyIsSpace(r[end-1]) {
		end--
	}
	return slices.Clone(r[:end])
}

// cutRunes cuts s to n code points, ending a cut text with "…".
func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(pyRStripRunes(r[:n-1])) + "…"
}

// normalizeMarker is the Python miner's normalize_marker.
func normalizeMarker(s string) string {
	return pyCollapse(strings.ToLower(s))
}

// termCounter is Python's Counter: counts kept in first-seen order.
type termCounter struct {
	order []string
	hits  map[string]int
}

func (c *termCounter) add(term string) {
	if c.hits == nil {
		c.hits = map[string]int{}
	}
	if _, ok := c.hits[term]; !ok {
		c.order = append(c.order, term)
	}
	c.hits[term]++
}

// top is Counter.most_common(n): most first, ties in first-seen order.
func (c *termCounter) top(n int) []TermCount {
	out := make([]TermCount, len(c.order))
	for i, term := range c.order {
		out[i] = TermCount{term: term, hits: c.hits[term]}
	}
	slices.SortStableFunc(out, func(x, y TermCount) int { return y.hits - x.hits })
	if len(out) > n {
		out = out[:n]
	}
	return out
}
