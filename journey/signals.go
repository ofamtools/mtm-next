// Package journey scores agent transcripts for design journeys: sessions in
// which the owner changes course and states design rules. It is pure: it
// reads what it is handed and never touches a store, a clock or the home
// folder. Every pattern, weight and limit lives in signals.json and matches
// the Python miner scripts/mine_design_journeys.py turn for turn.
package journey

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed signals.json
var defaultSignalsJSON []byte

// signalsFile is the shape of signals.json.
type signalsFile struct {
	PythonSpace      string         `json:"pythonSpace"`
	PythonWord       string         `json:"pythonWord"`
	Pivot            termsFile      `json:"pivot"`
	Design           termsFile      `json:"design"`
	SignalTurnWeight int            `json:"signalTurnWeight"`
	SkipPrefixes     []string       `json:"skipPrefixes"`
	WorkerPrompt     string         `json:"workerPrompt"`
	StripBlocks      string         `json:"stripBlocks"`
	StripTags        string         `json:"stripTags"`
	WakeNoticeHead   int            `json:"wakeNoticeHead"`
	WakeNotices      []string       `json:"wakeNotices"`
	UserRequest      string         `json:"userRequest"`
	Secrets          []secretFile   `json:"secrets"`
	Snippet          snippetLimits  `json:"snippet"`
	TopTerms         int            `json:"topTerms"`
	TitleMax         int            `json:"titleMax"`
	Themes           []themeFile    `json:"themes"`
	Evidence         []evidenceFile `json:"evidence"`
}

type termsFile struct {
	IgnoreCase bool     `json:"ignoreCase"`
	Weight     int      `json:"weight"`
	RankWeight int      `json:"rankWeight"`
	Terms      []string `json:"terms"`
}

type secretFile struct {
	Pattern string `json:"pattern"`
	Replace string `json:"replace"`
}

type themeFile struct {
	Name       string   `json:"name"`
	Summary    string   `json:"summary"`
	IgnoreCase bool     `json:"ignoreCase"`
	Terms      []string `json:"terms"`
}

type evidenceFile struct {
	Label   string `json:"label"`
	Pattern string `json:"pattern"`
	Group   int    `json:"group"`
	Link    bool   `json:"link"`
}

type snippetLimits struct {
	MaxLen    int `json:"maxLen"`
	Lead      int `json:"lead"`
	Snap      int `json:"snap"`
	Max       int `json:"max"`
	DedupeKey int `json:"dedupeKey"`
}

// Signals is signals.json compiled.
type Signals struct {
	pivot, design    wordTerms
	signalTurnWeight int
	skipPrefixes     []string
	workerPrompt     *regexp.Regexp
	stripBlocks      *regexp.Regexp
	stripTags        *regexp.Regexp
	wakeNoticeHead   int
	wakeNotices      []string
	userRequest      *regexp.Regexp
	secrets          []secretRule
	snippet          snippetLimits
	topTerms         int
	titleMax         int
	themes           []theme
	evidence         []evidenceRule
}

type secretRule struct {
	re      *regexp.Regexp
	replace string
}

type theme struct {
	name, summary string
	terms         wordTerms
}

type evidenceRule struct {
	label string
	re    *regexp.Regexp
	group int
	link  bool
}

// wordTerms matches Python's \b(t1|t2|...)\b: at each Unicode word boundary
// it tries the terms in order and takes the first whose end is a boundary
// too, which is what Python's backtracking does.
type wordTerms struct {
	weight, rankWeight int
	alts               []*regexp.Regexp
}

// hit is one match: its byte span and its text.
type hit struct {
	start, end int
	text       string
}

var defaultSignals = sync.OnceValues(func() (*Signals, error) { return ParseSignals(defaultSignalsJSON) })

// DefaultSignals is the embedded signals.json, parsed once. It panics on a
// bad embedded file, which its test catches before any live session.
func DefaultSignals() *Signals {
	s, err := defaultSignals()
	if err != nil {
		panic(err)
	}
	return s
}

// ParseSignals compiles a signals.json document.
func ParseSignals(raw []byte) (*Signals, error) {
	var f signalsFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("journey: signals: %w", err)
	}
	tr := pythonClasses{space: f.PythonSpace, word: f.PythonWord}
	if !isClass(tr.space) || !isClass(tr.word) {
		return nil, fmt.Errorf("journey: signals: pythonSpace and pythonWord must be [classes]")
	}
	s := &Signals{
		signalTurnWeight: f.SignalTurnWeight, skipPrefixes: f.SkipPrefixes,
		wakeNoticeHead: f.WakeNoticeHead, wakeNotices: f.WakeNotices,
		snippet: f.Snippet, topTerms: f.TopTerms, titleMax: f.TitleMax,
	}
	var err error
	if s.pivot, err = tr.terms(f.Pivot.Terms, f.Pivot.IgnoreCase); err != nil {
		return nil, err
	}
	s.pivot.weight, s.pivot.rankWeight = f.Pivot.Weight, f.Pivot.RankWeight
	if s.design, err = tr.terms(f.Design.Terms, f.Design.IgnoreCase); err != nil {
		return nil, err
	}
	s.design.weight, s.design.rankWeight = f.Design.Weight, f.Design.RankWeight
	for _, p := range []struct {
		dst **regexp.Regexp
		src string
	}{{&s.workerPrompt, f.WorkerPrompt}, {&s.stripBlocks, f.StripBlocks}, {&s.stripTags, f.StripTags}, {&s.userRequest, f.UserRequest}} {
		if *p.dst, err = tr.compile(p.src); err != nil {
			return nil, err
		}
	}
	for _, sec := range f.Secrets {
		re, err := tr.compile(sec.Pattern)
		if err != nil {
			return nil, err
		}
		s.secrets = append(s.secrets, secretRule{re: re, replace: sec.Replace})
	}
	for _, th := range f.Themes {
		terms, err := tr.terms(th.Terms, th.IgnoreCase)
		if err != nil {
			return nil, err
		}
		s.themes = append(s.themes, theme{name: th.Name, summary: th.Summary, terms: terms})
	}
	for _, ev := range f.Evidence {
		re, err := tr.compile(ev.Pattern)
		if err != nil {
			return nil, err
		}
		if ev.Group < 0 || ev.Group > re.NumSubexp() {
			return nil, fmt.Errorf("journey: signals: evidence %q has no group %d", ev.Label, ev.Group)
		}
		s.evidence = append(s.evidence, evidenceRule{label: ev.Label, re: re, group: ev.Group, link: ev.Link})
	}
	if s.snippet.MaxLen < 3 || s.snippet.Max < 1 || s.snippet.DedupeKey < 1 || s.topTerms < 1 || s.titleMax < 2 {
		return nil, fmt.Errorf("journey: signals: snippet, topTerms and titleMax limits must be positive")
	}
	return s, nil
}

// Clean returns the user's own words of one raw user message, or "" when the
// message is not the owner talking (a mail wake, an injected system block, a
// delegated worker prompt). It runs the Python miner's steps in its order.
func (s *Signals) Clean(raw string) string {
	txt := pyStrip(raw)
	if txt == "" || s.skipped(txt) {
		return ""
	}
	txt = s.stripBlocks.ReplaceAllString(txt, " ")
	txt = pyStrip(s.stripTags.ReplaceAllString(txt, " "))
	if txt == "" || s.skipped(txt) {
		return ""
	}
	head := strings.ToLower(runePrefix(txt, s.wakeNoticeHead))
	for _, notice := range s.wakeNotices {
		if strings.Contains(head, notice) {
			return ""
		}
	}
	return txt
}

func (s *Signals) skipped(txt string) bool {
	for _, prefix := range s.skipPrefixes {
		if strings.HasPrefix(txt, prefix) {
			return true
		}
	}
	return s.workerPrompt.MatchString(txt)
}

// Scrub replaces secrets (API keys, tokens, Bearer headers, key=value
// credentials) in text.
func (s *Signals) Scrub(text string) string {
	for _, rule := range s.secrets {
		text = rule.re.ReplaceAllString(text, rule.replace)
	}
	return text
}

// Count returns the pivot and design hits in text.
func (s *Signals) Count(text string) (pivot, design int) {
	return len(s.pivot.find(text)), len(s.design.find(text))
}

// unwrapUserRequest returns the inside of an Antigravity <USER_REQUEST>
// block, or raw when it has none.
func (s *Signals) unwrapUserRequest(raw string) string {
	if m := s.userRequest.FindStringSubmatch(raw); m != nil {
		return m[1]
	}
	return raw
}

// find returns the non-overlapping matches, left to right, as Python's
// finditer gives them.
func (w wordTerms) find(text string) []hit {
	var out []hit
	for i := 0; i <= len(text); {
		if pyBoundary(text, i) {
			if h, ok := w.matchAt(text, i); ok {
				out = append(out, h)
				i = h.end
				continue
			}
		}
		if i == len(text) {
			break
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		i += size
	}
	return out
}

// search is Python's re.search: the first match, if any.
func (w wordTerms) search(text string) (hit, bool) {
	for i := 0; i <= len(text); {
		if pyBoundary(text, i) {
			if h, ok := w.matchAt(text, i); ok {
				return h, true
			}
		}
		if i == len(text) {
			break
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		i += size
	}
	return hit{}, false
}

func (w wordTerms) matchAt(text string, i int) (hit, bool) {
	rest := text[i:]
	for _, alt := range w.alts {
		loc := alt.FindStringIndex(rest)
		if loc == nil || loc[1] == 0 || !pyBoundary(text, i+loc[1]) {
			continue
		}
		return hit{start: i, end: i + loc[1], text: rest[:loc[1]]}, true
	}
	return hit{}, false
}

// pythonClasses turns Python's Unicode \s and \w into RE2 classes.
type pythonClasses struct{ space, word string }

func (p pythonClasses) terms(terms []string, ignoreCase bool) (wordTerms, error) {
	open := "^(?:"
	if ignoreCase {
		open = "^(?i:"
	}
	var w wordTerms
	for _, term := range terms {
		re, err := regexp.Compile(open + p.translate(term) + ")")
		if err != nil {
			return wordTerms{}, fmt.Errorf("journey: signals: term %q: %w", term, err)
		}
		w.alts = append(w.alts, re)
	}
	return w, nil
}

func (p pythonClasses) compile(pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(p.translate(pattern))
	if err != nil {
		return nil, fmt.Errorf("journey: signals: pattern %q: %w", pattern, err)
	}
	return re, nil
}

// translate rewrites \s and \w as the Python classes: the whole [class]
// outside brackets and its inside within one.
func (p pythonClasses) translate(pattern string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if c == '\\' && i+1 < len(pattern) {
			next := pattern[i+1]
			class := ""
			switch next {
			case 's':
				class = p.space
			case 'w':
				class = p.word
			}
			if class != "" {
				if inClass {
					class = class[1 : len(class)-1]
				}
				b.WriteString(class)
			} else {
				b.WriteByte(c)
				b.WriteByte(next)
			}
			i++
			continue
		}
		switch {
		case c == '[' && !inClass:
			inClass = true
			b.WriteByte(c)
			// A ] right after [ or [^ is a literal member.
			if i+1 < len(pattern) && pattern[i+1] == '^' {
				b.WriteByte('^')
				i++
			}
			if i+1 < len(pattern) && pattern[i+1] == ']' {
				b.WriteByte(']')
				i++
			}
			continue
		case c == ']' && inClass:
			inClass = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

func isClass(s string) bool {
	return len(s) > 2 && s[0] == '[' && s[len(s)-1] == ']'
}

// pyIsWord is Python's Unicode \w: letters, numbers and the underscore.
func pyIsWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// pyIsSpace is Python's str.isspace and Unicode \s.
func pyIsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f, 0x85:
		return true
	}
	return unicode.Is(unicode.Z, r)
}

// pyBoundary is Python's Unicode \b at byte offset i.
func pyBoundary(text string, i int) bool {
	prev, next := false, false
	if i > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:i])
		prev = pyIsWord(r)
	}
	if i < len(text) {
		r, _ := utf8.DecodeRuneInString(text[i:])
		next = pyIsWord(r)
	}
	return prev != next
}

// pyStrip is Python's str.strip().
func pyStrip(s string) string { return strings.TrimFunc(s, pyIsSpace) }

// pyRStrip is Python's str.rstrip().
func pyRStrip(s string) string { return strings.TrimRightFunc(s, pyIsSpace) }

// pyCollapse is Python's re.sub(r"\s+", " ", s).strip().
func pyCollapse(s string) string {
	return strings.Join(strings.FieldsFunc(s, pyIsSpace), " ")
}

// runePrefix is s[:n] in code points.
func runePrefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}
