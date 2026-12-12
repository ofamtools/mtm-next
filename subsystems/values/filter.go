package values

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// MatchMode determines how a collection query matches property text.
type MatchMode string

const (
	MatchSubstring MatchMode = "substring"
	MatchFuzzy     MatchMode = "fuzzy"
	MatchRegex     MatchMode = "regex"
)

func (m MatchMode) resolved() MatchMode {
	switch m {
	case MatchFuzzy, MatchRegex:
		return m
	default:
		return MatchSubstring
	}
}

func (m MatchMode) next() MatchMode {
	switch m.resolved() {
	case MatchSubstring:
		return MatchFuzzy
	case MatchFuzzy:
		return MatchRegex
	default:
		return MatchSubstring
	}
}

// PropertyPredicate is a scalar value describing one property comparison.
// Builders copy these values; no predicate shares mutable state.
type PropertyPredicate struct {
	Field string    `json:"field"`
	Op    string    `json:"op"`
	Value string    `json:"value,omitempty"`
	Mode  MatchMode `json:"mode,omitempty"`
}

// FilterRule combines alternatives for a single property. Or joins this
// rule to the preceding rule, with AND groups evaluated before OR.
type FilterRule struct {
	Field        string              `json:"field"`
	Alternatives []PropertyPredicate `json:"alternatives"`
	Or           bool                `json:"or,omitempty"`
}

// FilterSpec combines inline text, scalar predicates and structured rules.
type FilterSpec struct {
	Query      string    `json:"query"`
	Mode       MatchMode `json:"mode,omitempty"`
	Field      string    `json:"field,omitempty"`
	predicates []PropertyPredicate
	rules      []FilterRule
	all        []FilterSpec
}

// Predicates returns an independent copy of the structured predicates.
func (f FilterSpec) Predicates() []PropertyPredicate { return slices.Clone(f.predicates) }

// Rules returns a copy of the structured rule expression.
func (f FilterSpec) Rules() []FilterRule {
	rules := slices.Clone(f.rules)
	for i := range rules {
		rules[i].Alternatives = slices.Clone(rules[i].Alternatives)
	}
	return rules
}

func (f FilterSpec) withoutEmptyRules() FilterSpec {
	f.rules = slices.DeleteFunc(slices.Clone(f.rules), func(rule FilterRule) bool { return len(rule.Alternatives) == 0 })
	return f
}

func (f FilterSpec) WithRules(rules []FilterRule) FilterSpec {
	f.rules = rules
	f.rules = f.Rules()
	return f
}

// WithPredicate returns a filter containing p once.
func (f FilterSpec) WithPredicate(p PropertyPredicate) FilterSpec {
	if !slices.Contains(f.predicates, p) {
		f.predicates = append(f.Predicates(), p)
	}
	return f
}

// TogglePredicate adds p or removes the identical comparison.
func (f FilterSpec) TogglePredicate(p PropertyPredicate) FilterSpec {
	if slices.Contains(f.predicates, p) {
		return f.RemovePredicate(p)
	}
	return f.WithPredicate(p)
}

// RemovePredicate removes the identical comparison without changing other filters.
func (f FilterSpec) RemovePredicate(p PropertyPredicate) FilterSpec {
	f.predicates = slices.DeleteFunc(f.Predicates(), func(current PropertyPredicate) bool { return current == p })
	return f
}

// ClearPredicates leaves the text query intact.
func (f FilterSpec) ClearPredicates() FilterSpec { f.predicates, f.rules = nil, nil; return f }

// And preserves each query's own text semantics while requiring both filters.
func (f FilterSpec) And(other FilterSpec) FilterSpec {
	if !other.Active() {
		return f
	}
	if !f.Active() {
		return other
	}
	f.all = append(slices.Clone(f.all), other)
	return f
}

// ReferencesField reports whether a structured or inline predicate names field.
func (f FilterSpec) ReferencesField(field string) bool {
	for _, p := range f.PropertyPredicates([]Field{{Name: field}}) {
		if strings.EqualFold(p.Field, field) {
			return true
		}
	}
	return false
}

// withoutField removes a facet's comparisons while keeping the other query context.
func (f FilterSpec) withoutField(field string) FilterSpec {
	f.predicates = slices.DeleteFunc(f.Predicates(), func(p PropertyPredicate) bool { return strings.EqualFold(p.Field, field) })
	f.rules = slices.DeleteFunc(f.Rules(), func(rule FilterRule) bool { return strings.EqualFold(rule.Field, field) })
	var terms []string
	removed := false
	for _, token := range queryTokens(f.Query) {
		predicate, ok := inlinePredicate(token)
		if ok && strings.EqualFold(predicate.Field, field) {
			removed = true
		} else {
			terms = append(terms, token)
		}
	}
	if removed {
		f.Query = strings.Join(terms, " ")
	}
	f.all = slices.Clone(f.all)
	for i, filter := range f.all {
		f.all[i] = filter.withoutField(field)
	}
	return f
}

// filterJSON exposes the complete filter vocabulary through its JSON schema.
type filterJSON struct {
	Query      string              `json:"query"`
	Mode       MatchMode           `json:"mode,omitempty"`
	Field      string              `json:"field,omitempty"`
	Predicates []PropertyPredicate `json:"predicates,omitempty"`
	Rules      []FilterRule        `json:"rules,omitempty"`
	All        []FilterSpec        `json:"all,omitempty"`
}

func (f FilterSpec) MarshalJSON() ([]byte, error) {
	return json.Marshal(filterJSON{f.Query, f.Mode, f.Field, f.Predicates(), f.Rules(), slices.Clone(f.all)})
}

func (f *FilterSpec) UnmarshalJSON(raw []byte) error {
	var value filterJSON
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	*f = FilterSpec{Query: value.Query, Mode: value.Mode, Field: value.Field, predicates: slices.Clone(value.Predicates), all: slices.Clone(value.All), rules: value.Rules}
	return nil
}

// Active reports whether any text or structured comparison is present.
func (f FilterSpec) Active() bool {
	return strings.TrimSpace(f.Query) != "" || len(f.predicates) != 0 || len(f.all) != 0 || len(f.rules) != 0
}

func (f FilterSpec) equivalent(other FilterSpec) bool {
	return (f.Query == other.Query && f.Mode.resolved() == other.Mode.resolved() && f.Field == other.Field && slices.Equal(f.predicates, other.predicates) && slices.EqualFunc(f.rules, other.rules, sameFilterRule) && slices.EqualFunc(f.all, other.all, FilterSpec.equivalent)) || (!f.Active() && !other.Active())
}

func sameFilterRule(a, b FilterRule) bool {
	return a.Field == b.Field && a.Or == b.Or && slices.Equal(a.Alternatives, b.Alternatives)
}

// PropertyPredicates includes recognized inline comparisons alongside structured ones.
// The complete collection's fields distinguish a property from a literal kind:id.
func (f FilterSpec) PropertyPredicates(fields []Field) []PropertyPredicate {
	predicates, _ := f.parse(fields)
	for i, p := range predicates {
		predicates[i] = p.normalizedOperator()
	}
	for _, rule := range f.rules {
		for _, p := range rule.Alternatives {
			p.Field = rule.Field
			predicates = append(predicates, p.normalizedOperator())
		}
	}
	for _, filter := range f.all {
		predicates = append(predicates, filter.PropertyPredicates(fields)...)
	}
	return predicates
}

func (f FilterSpec) parse(fields []Field) ([]PropertyPredicate, []string) {
	names := make(map[string]string, len(fields))
	for _, field := range fields {
		names[strings.ToLower(field.Name)] = field.Name
	}
	predicates := f.Predicates()
	var terms []string
	for _, token := range queryTokens(f.Query) {
		p, ok := inlinePredicate(token)
		name, known := names[strings.ToLower(p.Field)]
		if ok && known {
			p.Field = name
			predicates = append(predicates, p)
		} else {
			terms = append(terms, token)
		}
	}
	return predicates, terms
}

// resolved binds inline property names against a shared collection vocabulary
// before separate source queries are evaluated (including empty sibling groups).
func (f FilterSpec) resolved(fields []Field) FilterSpec {
	predicates, terms := f.parse(fields)
	f.all = slices.Clone(f.all)
	for i, filter := range f.all {
		f.all[i] = filter.resolved(fields)
	}
	if len(predicates) == len(f.predicates) {
		return f
	}
	f.Query, f.predicates = "", predicates
	for _, term := range terms {
		f.all = append(f.all, FilterSpec{Query: term, Mode: f.Mode, Field: f.Field})
	}
	return f
}

func (f FilterSpec) matcher(fields ...Field) func(Record) bool {
	return f.matcherAt(time.Now(), fields)
}

func (f FilterSpec) matcherAt(now time.Time, fields []Field) func(Record) bool {
	predicates, terms := f.parse(fields)
	// Preserve literal phrase and regex semantics for ordinary text queries.
	if len(predicates) == len(f.predicates) {
		terms = []string{strings.TrimSpace(f.Query)}
	}
	matches := make([]func(string) bool, len(terms))
	for i, term := range terms {
		matches[i] = textMatcher(term, f.Mode)
	}
	all := make([]func(Record) bool, len(f.all))
	for i, filter := range f.all {
		all[i] = filter.matcherAt(now, fields)
	}
	predMatches := make([]func(Field) bool, len(predicates))
	for i, p := range predicates {
		predMatches[i] = p.matcher(now)
	}
	rules := ruleMatcher(f.rules, now)
	return func(rec Record) bool {
		if !rules(rec) {
			return false
		}
		for _, match := range all {
			if !match(rec) {
				return false
			}
		}
		for i, p := range predicates {
			if !predMatches[i](rec.Field(p.Field)) {
				return false
			}
		}
		for _, match := range matches {
			if !recordTextMatches(rec, f.Field, match) {
				return false
			}
		}
		return true
	}
}

func ruleMatcher(rules []FilterRule, now time.Time) func(Record) bool {
	type clause struct {
		field   string
		matches []func(Field) bool
	}
	var groups [][]clause
	for _, rule := range rules {
		if len(rule.Alternatives) == 0 {
			continue
		}
		if len(groups) == 0 || rule.Or {
			groups = append(groups, nil)
		}
		c := clause{field: rule.Field}
		for _, p := range rule.Alternatives {
			c.matches = append(c.matches, p.matcher(now))
		}
		last := len(groups) - 1
		groups[last] = append(groups[last], c)
	}
	return func(rec Record) bool {
		if len(groups) == 0 {
			return true
		}
		for _, group := range groups {
			matched := true
			for _, c := range group {
				field := rec.Field(c.field)
				if !slices.ContainsFunc(c.matches, func(match func(Field) bool) bool { return match(field) }) {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
		return false
	}
}

func recordTextMatches(rec Record, field string, match func(string) bool) bool {
	if field != "" {
		return match(rec.Field(field).DisplayText())
	}
	if match(rec.Title()) || match(rec.Ref().String()) {
		return true
	}
	for _, f := range rec.Fields() {
		if match(f.DisplayText()) {
			return true
		}
	}
	return false
}

func (f Field) isEmpty() bool {
	return f.IsZero() || strings.TrimSpace(f.DisplayText()) == ""
}

func (p PropertyPredicate) matches(field Field) bool {
	return p.matcher(time.Now())(field)
}

func (f Field) matchesValue(value string) bool {
	if strings.EqualFold(f.DisplayText(), value) || (f.Value != nil && strings.EqualFold(fmt.Sprint(f.Value), value)) {
		return true
	}
	if ref, ok := f.AsRef(); ok && f.RefKind != "" &&
		(strings.EqualFold(ref.String(), value) || (ref.Kind == f.RefKind && strings.EqualFold(ref.ID, value))) {
		return true
	}
	return f.Kind == FieldMulti && slices.ContainsFunc(fieldSelection(f), func(item string) bool {
		member := f
		member.Kind, member.Value = FieldText, item
		return member.matchesValue(value)
	})
}

func inlinePredicate(token string) (PropertyPredicate, bool) {
	at := strings.IndexAny(token, ":=")
	if at <= 0 {
		return PropertyPredicate{}, false
	}
	field, value := token[:at], token[at+1:]
	op := "eq"
	if strings.HasSuffix(field, "!") && token[at] == '=' {
		field = strings.TrimSuffix(field, "!")
		op = "neq"
	}
	if strings.HasPrefix(field, "-") {
		field = strings.TrimPrefix(field, "-")
		op = "neq"
	}
	nonempty := strings.HasPrefix(field, "+")
	field = strings.TrimPrefix(field, "+")
	if field == "" {
		return PropertyPredicate{}, false
	}
	quoted := len(value) > 0 && (value[0] == '"' || value[0] == '\'')
	if token[at] == ':' && !nonempty && op == "eq" && !quoted {
		if op, operand, ok := operatorShorthand(value); ok {
			return PropertyPredicate{Field: field, Op: op, Value: operand}, true
		}
	}
	value = unquoteQueryValue(value)
	if nonempty {
		op = "nonempty"
	} else if !quoted && op == "eq" {
		switch strings.ToLower(value) {
		case "", "empty", "none":
			op = "empty"
		case "*":
			op = "nonempty"
		}
	}
	return PropertyPredicate{Field: field, Op: op, Value: value}, true
}

// queryTokens splits outside quotes and operator calls, preserving escapes.
func queryTokens(query string) []string {
	var tokens []string
	start, callEnd, quote, escaped := -1, -1, rune(0), false
	for i, r := range query {
		if start < 0 {
			if unicode.IsSpace(r) {
				continue
			}
			start = i
			callEnd = i + operatorCallEnd(query[i:])
		}
		if i <= callEnd {
			continue
		}
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && quote != 0 {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if unicode.IsSpace(r) {
			tokens = append(tokens, query[start:i])
			start = -1
		}
	}
	if start >= 0 {
		tokens = append(tokens, query[start:])
	}
	return tokens
}

func unquoteQueryValue(value string) string {
	if len(value) == 0 || (value[0] != '"' && value[0] != '\'') {
		return value
	}
	quote := value[0]
	value = value[1:]
	if len(value) > 0 && value[len(value)-1] == quote {
		value = value[:len(value)-1]
	}
	value = strings.ReplaceAll(value, "\\"+string(quote), string(quote))
	return strings.ReplaceAll(value, `\\`, `\`)
}

func textMatcher(query string, mode MatchMode) func(string) bool {
	lower := strings.ToLower(query)
	switch mode {
	case MatchFuzzy:
		needle := []rune(lower)
		return func(text string) bool {
			matched := 0
			for _, r := range strings.ToLower(text) {
				if matched == len(needle) {
					break
				}
				if r == needle[matched] {
					matched++
				}
			}
			return matched == len(needle)
		}
	case MatchRegex:
		if pattern, err := regexp.Compile("(?i)" + query); err == nil {
			return pattern.MatchString
		}
	}
	// An incomplete or invalid regex remains usable as a literal filter.
	return func(text string) bool { return strings.Contains(strings.ToLower(text), lower) }
}
