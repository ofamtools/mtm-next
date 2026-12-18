package catalog

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// ConflictKind names one category of binding diagnostic reported by the
// static catalog conflict analyzer.
type ConflictKind string

const (
	ConflictExactCollision ConflictKind = "exact_collision"
	ConflictShadowed       ConflictKind = "shadowed"
	ConflictReservedKey    ConflictKind = "reserved_key"
	ConflictDanglingVerb   ConflictKind = "dangling_verb"
	ConflictUnbound        ConflictKind = "unbound"
)

// Conflict severity levels returned on BindingConflict.Severity and
// HighestSeverity.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// BindingConflict is a pure value diagnostic attached to one binding rule.
type BindingConflict struct {
	Kind       ConflictKind `json:"kind"`
	Severity   string       `json:"severity"`
	RuleID     string       `json:"ruleID"`
	PeerRuleID string       `json:"peerRuleID,omitempty"`
	Keys       []string     `json:"keys,omitempty"`
	Mode       string       `json:"mode,omitempty"`
	NounKind   string       `json:"nounKind,omitempty"`
	Verb       string       `json:"verb,omitempty"`
	Summary    string       `json:"summary"`
}

// HighestSeverity returns the strongest severity present in conflicts
// ("error" > "warning" > "info"), or "" when conflicts is empty.
func HighestSeverity(conflicts []BindingConflict) string {
	best := ""
	for _, c := range conflicts {
		switch c.Severity {
		case SeverityError:
			return SeverityError
		case SeverityWarning:
			best = SeverityWarning
		case SeverityInfo:
			if best == "" {
				best = SeverityInfo
			}
		}
	}
	return best
}

// AnalyzeConflicts inspects the live catalog's full ruleset and verb table and
// returns diagnostics keyed by RuleID.
func (c *Catalog) AnalyzeConflicts() map[string][]BindingConflict {
	return c.engine.analyzeConflicts()
}

func (e *engine) analyzeConflicts() map[string][]BindingConflict {
	e.mu.RLock()
	rules := make([]values.BindingRule, len(e.bindings))
	for i, b := range e.bindings {
		rules[i] = cloneRule(b)
	}
	verbs := slices.Clone(e.verbs)
	e.mu.RUnlock()
	return AnalyzeRules(rules, verbs)
}

// AnalyzeConflicts inspects a values.Catalog snapshot and returns diagnostics
// keyed by RuleID.
func AnalyzeConflicts(cat values.Catalog) map[string][]BindingConflict {
	verbs := cat.AllVerbs()
	rules := collectCatalogRules(cat, verbs)
	return AnalyzeRules(rules, verbs)
}

// AnalyzeRules inspects an arbitrary slice of binding rules against a verb
// table and returns diagnostics keyed by RuleID.
func AnalyzeRules(rules []values.BindingRule, verbs []values.VerbSpec) map[string][]BindingConflict {
	verbSet := make(map[string]bool, len(verbs))
	for _, v := range verbs {
		if v.ID != "" {
			verbSet[v.ID] = true
		}
	}

	out := map[string][]BindingConflict{}
	type indexedRule struct {
		id   string
		rule values.BindingRule
	}
	active := make([]indexedRule, 0, len(rules))

	for _, rule := range rules {
		if !rule.IsEnabled() {
			continue
		}
		id := RuleID(rule)
		if rule.Unbind {
			appendConflict(out, BindingConflict{
				Kind:     ConflictUnbound,
				Severity: SeverityInfo,
				RuleID:   id,
				Keys:     slices.Clone(rule.Keys),
				Mode:     rule.Mode,
				NounKind: rule.NounKind,
				Verb:     rule.Verb,
				Summary:  fmt.Sprintf("unbinds %s on %s", formatTrigger(rule), formatScope(rule)),
			})
			continue
		}

		if msg, violated := reservedKeyViolation(rule); violated {
			appendConflict(out, BindingConflict{
				Kind:     ConflictReservedKey,
				Severity: SeverityError,
				RuleID:   id,
				Keys:     slices.Clone(rule.Keys),
				Mode:     rule.Mode,
				NounKind: rule.NounKind,
				Verb:     rule.Verb,
				Summary:  msg,
			})
		}

		if rule.Verb == "" || !verbSet[rule.Verb] {
			appendConflict(out, BindingConflict{
				Kind:     ConflictDanglingVerb,
				Severity: SeverityError,
				RuleID:   id,
				Keys:     slices.Clone(rule.Keys),
				Mode:     rule.Mode,
				NounKind: rule.NounKind,
				Verb:     rule.Verb,
				Summary:  fmt.Sprintf("verb %q is not registered in the catalog", rule.Verb),
			})
		}

		active = append(active, indexedRule{id: id, rule: rule})
	}

	// Group active rules by trigger so pairwise collision/shadow checks stay fast.
	byTrigger := map[string][]indexedRule{}
	triggerOrder := make([]string, 0)
	for _, item := range active {
		tk := triggerKey(item.rule)
		if tk == "" {
			continue
		}
		if _, ok := byTrigger[tk]; !ok {
			triggerOrder = append(triggerOrder, tk)
		}
		byTrigger[tk] = append(byTrigger[tk], item)
	}

	for _, tk := range triggerOrder {
		group := byTrigger[tk]
		for i := 0; i < len(group); i++ {
			a := group[i]
			for j := i + 1; j < len(group); j++ {
				b := group[j]
				if guardsDisjoint(a.rule, b.rule) || modesDisjoint(a.rule, b.rule) {
					continue
				}
				if a.rule.NounKind == b.rule.NounKind && a.rule.Mode == b.rule.Mode && a.rule.Capture == b.rule.Capture && a.rule.Priority == b.rule.Priority {
					summaryA := fmt.Sprintf("collides with %s (%s) on %s", b.rule.Verb, formatScope(b.rule), formatTrigger(a.rule))
					summaryB := fmt.Sprintf("collides with %s (%s) on %s", a.rule.Verb, formatScope(a.rule), formatTrigger(b.rule))
					appendConflict(out, BindingConflict{
						Kind:       ConflictExactCollision,
						Severity:   SeverityError,
						RuleID:     a.id,
						PeerRuleID: b.id,
						Keys:       slices.Clone(a.rule.Keys),
						Mode:       a.rule.Mode,
						NounKind:   a.rule.NounKind,
						Verb:       a.rule.Verb,
						Summary:    summaryA,
					})
					if b.id != a.id {
						appendConflict(out, BindingConflict{
							Kind:       ConflictExactCollision,
							Severity:   SeverityError,
							RuleID:     b.id,
							PeerRuleID: a.id,
							Keys:       slices.Clone(b.rule.Keys),
							Mode:       b.rule.Mode,
							NounKind:   b.rule.NounKind,
							Verb:       b.rule.Verb,
							Summary:    summaryB,
						})
					}
					continue
				}

				if reason, ok := shadowReason(a.rule, b.rule); ok {
					appendConflict(out, BindingConflict{
						Kind:       ConflictShadowed,
						Severity:   SeverityWarning,
						RuleID:     b.id,
						PeerRuleID: a.id,
						Keys:       slices.Clone(b.rule.Keys),
						Mode:       b.rule.Mode,
						NounKind:   b.rule.NounKind,
						Verb:       b.rule.Verb,
						Summary:    fmt.Sprintf("shadowed by %s (%s): %s", a.rule.Verb, formatScope(a.rule), reason),
					})
				} else if reason, ok := shadowReason(b.rule, a.rule); ok {
					appendConflict(out, BindingConflict{
						Kind:       ConflictShadowed,
						Severity:   SeverityWarning,
						RuleID:     a.id,
						PeerRuleID: b.id,
						Keys:       slices.Clone(a.rule.Keys),
						Mode:       a.rule.Mode,
						NounKind:   a.rule.NounKind,
						Verb:       a.rule.Verb,
						Summary:    fmt.Sprintf("shadowed by %s (%s): %s", b.rule.Verb, formatScope(b.rule), reason),
					})
				}
			}
		}
	}

	return out
}

func collectCatalogRules(cat values.Catalog, verbs []values.VerbSpec) []values.BindingRule {
	if all, ok := any(cat).(interface{ AllBindings() []values.BindingRule }); ok {
		return all.AllBindings()
	}

	kindSet := map[string]bool{"*": true}
	if listed, ok := any(cat).(interface{ NounKinds() []string }); ok {
		for _, k := range listed.NounKinds() {
			if k != "" {
				kindSet[k] = true
			}
		}
	} else {
		for _, v := range verbs {
			if v.NounKind != "" {
				kindSet[v.NounKind] = true
			}
			if prefix, _ := SplitVerbID(v.ID); prefix != "" {
				kindSet[prefix] = true
			}
		}
		for _, r := range cat.CaptureBindings() {
			if r.NounKind != "" {
				kindSet[r.NounKind] = true
			}
		}
		if defaults, err := embeddedBindings(); err == nil {
			for _, r := range defaults {
				if r.NounKind != "" {
					kindSet[r.NounKind] = true
				}
			}
		}
		if defaultVerbs, err := embeddedVerbs(); err == nil {
			for _, v := range defaultVerbs {
				if v.NounKind != "" {
					kindSet[v.NounKind] = true
				}
			}
		}
	}

	kinds := make([]string, 0, len(kindSet))
	for k := range kindSet {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)

	var rules []values.BindingRule
	seen := map[string]bool{}
	for _, k := range kinds {
		for _, r := range cat.Noun(k).BindingRules() {
			rules = append(rules, r)
			seen[RuleID(r)] = true
		}
	}
	for _, r := range cat.CaptureBindings() {
		if !seen[RuleID(r)] {
			rules = append(rules, r)
			seen[RuleID(r)] = true
		}
	}
	return rules
}

func appendConflict(out map[string][]BindingConflict, c BindingConflict) {
	for _, existing := range out[c.RuleID] {
		if existing.Kind == c.Kind && existing.PeerRuleID == c.PeerRuleID && existing.Summary == c.Summary {
			return
		}
	}
	out[c.RuleID] = append(out[c.RuleID], c)
}

func reservedKeyViolation(rule values.BindingRule) (string, bool) {
	if len(rule.Keys) == 0 {
		return "", false
	}
	if len(rule.Keys) == 1 && rule.Keys[0] == "?" {
		if rule.Verb == "app.help" {
			return "", false
		}
		return fmt.Sprintf(`reserved key "?" must bind to app.help, not %q`, rule.Verb), true
	}
	isPrevNextBracket := (len(rule.Keys) == 1 && (rule.Keys[0] == "[" || rule.Keys[0] == "]")) ||
		(len(rule.Keys) == 2 && rule.Keys[0] == "g" && (rule.Keys[1] == "[" || rule.Keys[1] == "]"))
	if isPrevNextBracket {
		switch rule.Verb {
		case "screen.prevTab", "screen.nextTab", "page.prev", "page.next":
			return "", false
		default:
			return fmt.Sprintf("reserved key %q must bind to page/tab navigation (screen.prevTab/screen.nextTab or page.prev/page.next), not %q",
				strings.Join(rule.Keys, " "), rule.Verb), true
		}
	}
	return "", false
}

// shadowReason reports whether winner unconditionally shadows loser (same
// trigger, non-disjoint guards and modes) without when/setting differentiation.
func shadowReason(winner, loser values.BindingRule) (string, bool) {
	if !winnerCoversGuards(winner, loser) {
		return "", false
	}

	// Capture rule shadowing a non-capture rule in an overlapping scope.
	if winner.Capture && !loser.Capture {
		if !captureOverlaps(winner, loser) {
			return "", false
		}
		return "capture binding intercepts before non-capture binding", true
	}
	if winner.Capture != loser.Capture {
		return "", false
	}
	if winner.Priority != loser.Priority {
		if winner.Priority > loser.Priority && captureOverlaps(winner, loser) {
			return fmt.Sprintf("priority %d precedes priority %d", winner.Priority, loser.Priority), true
		}
		return "", false
	}

	// More-specific mode shadowing a mode-agnostic rule on the same noun.
	if winner.NounKind == loser.NounKind && winner.Mode != "" && loser.Mode == "" {
		return fmt.Sprintf("mode %q overrides mode-agnostic binding", winner.Mode), true
	}

	// Specific noun shadowing a wildcard "*" binding in an overlapping mode.
	if winner.NounKind != "*" && loser.NounKind == "*" {
		if winner.Mode == loser.Mode || winner.Mode == "" || loser.Mode == "" {
			return fmt.Sprintf("noun %q overrides wildcard \"*\" binding", winner.NounKind), true
		}
	}

	return "", false
}

func captureOverlaps(winner, loser values.BindingRule) bool {
	sameOrWildcardNoun := winner.NounKind == loser.NounKind ||
		loser.NounKind == "*" ||
		winner.NounKind == "app" ||
		winner.NounKind == "screen"
	if !sameOrWildcardNoun {
		return false
	}
	return winner.Mode == "" || loser.Mode == "" || winner.Mode == loser.Mode
}

// winnerCoversGuards reports whether winner can shadow loser without a narrower
// when or ifSetting guard differentiating them.
func winnerCoversGuards(winner, loser values.BindingRule) bool {
	wWhen := normalizeExpr(winner.When)
	lWhen := normalizeExpr(loser.When)
	if wWhen != "" && wWhen != lWhen {
		return false
	}
	wSet := strings.TrimSpace(winner.IfSetting)
	lSet := strings.TrimSpace(loser.IfSetting)
	if wSet != "" && wSet != lSet {
		return false
	}
	return true
}

func guardsDisjoint(a, b values.BindingRule) bool {
	return isComplement(a.IfSetting, b.IfSetting) || isComplement(a.When, b.When)
}

func modesDisjoint(a, b values.BindingRule) bool {
	if a.Mode != "" && b.Mode != "" && a.Mode != b.Mode {
		return true
	}
	if a.Mode != "" && slices.Contains(b.ExceptModes, a.Mode) {
		return true
	}
	if b.Mode != "" && slices.Contains(a.ExceptModes, b.Mode) {
		return true
	}
	return false
}

func isComplement(a, b string) bool {
	na := normalizeExpr(a)
	nb := normalizeExpr(b)
	if na == "" || nb == "" {
		return false
	}
	termsA := splitTopLevelAnd(na)
	termsB := splitTopLevelAnd(nb)
	for _, ta := range termsA {
		negA := negateExpr(ta)
		for _, tb := range termsB {
			if negA == tb || negateExpr(tb) == ta {
				return true
			}
		}
	}
	return false
}

func splitTopLevelAnd(expr string) []string {
	var out []string
	depth := 0
	inQuote := byte(0)
	start := 0
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(expr) {
				i++
			} else if c == inQuote {
				inQuote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 && i+1 < len(expr) && expr[i+1] == '|' {
				return []string{expr}
			}
		case '&':
			if depth == 0 && i+1 < len(expr) && expr[i+1] == '&' {
				if term := normalizeExpr(expr[start:i]); term != "" {
					out = append(out, term)
				}
				i++
				start = i + 1
			}
		}
	}
	if term := normalizeExpr(expr[start:]); term != "" {
		out = append(out, term)
	}
	return out
}

func normalizeExpr(s string) string {
	s = strings.TrimSpace(s)
	for strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") && balancedParens(s[1:len(s)-1]) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func negateExpr(s string) string {
	if strings.HasPrefix(s, "!") {
		return normalizeExpr(strings.TrimPrefix(s, "!"))
	}
	return "!" + s
}

func balancedParens(s string) bool {
	depth := 0
	for _, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func triggerKey(rule values.BindingRule) string {
	if rule.KeysFrom != "" {
		return "from:" + rule.KeysFrom
	}
	if rule.Class != "" {
		return "class:" + rule.Class
	}
	if len(rule.Keys) > 0 {
		return "keys:" + strings.Join(rule.Keys, "\x00")
	}
	return ""
}

func formatTrigger(rule values.BindingRule) string {
	if rule.KeysFrom != "" {
		return "from:" + rule.KeysFrom
	}
	if rule.Class != "" {
		return "class:" + rule.Class
	}
	return strings.Join(rule.Keys, " ")
}

func formatScope(rule values.BindingRule) string {
	scope := rule.NounKind
	if rule.Mode != "" {
		scope += "/" + rule.Mode
	}
	if rule.Capture {
		scope += " [capture]"
	}
	return scope
}
