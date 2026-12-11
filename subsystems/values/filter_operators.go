package values

import (
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type filterOperator struct {
	op, label, hint string
	mode            MatchMode
}

// This order is shared by Space on the operator pill and Ctrl+T.
var filterOperators = []filterOperator{
	{op: "pattern", label: "substring", hint: "Pattern", mode: MatchSubstring},
	{op: "pattern", label: "fuzzy", hint: "Pattern", mode: MatchFuzzy},
	{op: "pattern", label: "regex", hint: "Pattern", mode: MatchRegex},
	{op: "like", label: "like", hint: "%pattern%"},
	{op: "not_like", label: "not like", hint: "%pattern%"},
	{op: "eq", label: "=", hint: "value"},
	{op: "neq", label: "!=", hint: "value"},
	{op: "gt", label: ">", hint: "value"},
	{op: "gte", label: ">=", hint: "value"},
	{op: "lt", label: "<", hint: "value"},
	{op: "lte", label: "<=", hint: "value"},
	{op: "between", label: "between", hint: "min..max"},
	{op: "in", label: "in", hint: "a, b, c"},
	{op: "not_in", label: "not in", hint: "a, b, c"},
}

func (p PropertyPredicate) operatorIndex() int {
	switch p.Op {
	case "", "pattern", "contains", "empty", "nonempty", "unset":
		for i, operator := range filterOperators {
			if operator.mode == p.Mode.resolved() {
				return i
			}
		}
	default:
		for i, operator := range filterOperators {
			if operator.op == p.Op {
				return i
			}
		}
	}
	return -1
}

func (p PropertyPredicate) operator() filterOperator {
	if p.Op == "not_between" {
		return filterOperator{op: p.Op, label: "not between", hint: "min..max"}
	}
	return filterOperators[max(0, p.operatorIndex())]
}

func (p PropertyPredicate) nextOperator() PropertyPredicate {
	next := (p.operatorIndex() + 1) % len(filterOperators)
	p.Op, p.Mode = filterOperators[next].op, filterOperators[next].mode
	return p
}

func (p PropertyPredicate) richOperator() bool {
	switch p.Op {
	case "", "pattern", "contains", "eq", "empty", "nonempty", "unset":
		return false
	default:
		return p.operatorIndex() >= 0 || p.Op == "not_between"
	}
}

func (p PropertyPredicate) hasOperand() bool {
	switch p.Op {
	case "", "pattern", "contains", "eq":
		return true
	default:
		return p.richOperator()
	}
}

func (p PropertyPredicate) withOperand() PropertyPredicate {
	if !p.hasOperand() {
		p.Op = "pattern"
	}
	return p
}

func (p PropertyPredicate) normalizedOperator() PropertyPredicate {
	if (p.Op == "" || p.Op == "pattern") && p.Mode.resolved() == MatchSubstring {
		if op, value, ok := operatorShorthand(p.Value); ok {
			p.Op, p.Value, p.Mode = op, value, ""
		}
	}
	return p
}

func operatorShorthand(raw string) (op, value string, ok bool) {
	value = strings.TrimSpace(raw)
	for _, prefix := range []struct{ symbol, op string }{
		{">=", "gte"}, {"<=", "lte"}, {"!=", "neq"}, {">", "gt"}, {"<", "lt"}, {"=", "eq"},
	} {
		if rest, found := strings.CutPrefix(value, prefix.symbol); found {
			if rest = strings.TrimSpace(rest); rest != "" {
				return prefix.op, unquoteQueryValue(rest), true
			}
			return "", raw, false
		}
	}
	if name, args, found := strings.Cut(value, "("); found {
		if op := callOperator(name); op != "" && strings.HasSuffix(args, ")") {
			args = strings.TrimSpace(args[:len(args)-1])
			if (op == "like" || op == "not_like") && len(args) >= 2 && args[0] == args[len(args)-1] {
				args = unquoteQueryValue(args)
			}
			return op, args, true
		}
	}
	if _, _, valid := rangeBounds(value); valid && !strings.HasPrefix(value, "\"") && !strings.HasPrefix(value, "'") {
		return "between", value, true
	}
	return "", raw, false
}

func callOperator(name string) string {
	switch strings.ToLower(name) {
	case "in", "not_in", "like", "not_like", "between", "not_between":
		return strings.ToLower(name)
	}
	return ""
}

// operatorCallEnd locates a function-style operand so its whitespace remains
// in the inline token. Closing parentheses inside a pattern can be quoted.
func operatorCallEnd(query string) int {
	separator := strings.IndexFunc(query, func(r rune) bool {
		return r == ':' || r == '=' || unicode.IsSpace(r)
	})
	if separator <= 0 || (query[separator] != ':' && query[separator] != '=') {
		return -1
	}
	name, _, found := strings.Cut(query[separator+1:], "(")
	if !found || callOperator(name) == "" {
		return -1
	}
	first := separator + len(name) + 2
	args := strings.TrimLeftFunc(query[first:], unicode.IsSpace)
	first = len(query) - len(args)
	var quote byte
	if len(args) > 0 && (args[0] == '"' || args[0] == '\'') && strings.ContainsRune(args[1:], rune(args[0])) {
		quote = args[0]
		first++
	}
	for i := first; i < len(query); i++ {
		if quote != 0 {
			if query[i] == '\\' {
				i++
				continue
			}
			if query[i] == quote {
				quote = 0
			}
			continue
		}
		if query[i] == ')' {
			next, _ := utf8.DecodeRuneInString(query[i+1:])
			if i+1 == len(query) || unicode.IsSpace(next) {
				return i
			}
		}
	}
	return -1
}

func rangeBounds(value string) (min, max string, valid bool) {
	min, max, found := strings.Cut(value, "..")
	min, max = strings.TrimSpace(min), strings.TrimSpace(max)
	return min, max, found && (min != "" || max != "") && !strings.Contains(max, "..")
}

func (p PropertyPredicate) matcher(now time.Time) func(Field) bool {
	p = p.normalizedOperator()
	switch p.Op {
	case "", "pattern", "contains":
		match := textMatcher(p.Value, p.Mode)
		return func(field Field) bool { return match(field.DisplayText()) }
	case "eq":
		return func(field Field) bool { return field.matchesValue(p.Value) }
	case "neq":
		return func(field Field) bool { return !field.matchesValue(p.Value) }
	case "empty":
		return Field.isEmpty
	case "unset":
		return func(field Field) bool { return field.Value == nil }
	case "nonempty":
		return func(field Field) bool { return !field.isEmpty() }
	case "gt", "gte", "lt", "lte":
		bound := newFilterBound(p.Value, p.Op == "lte", now)
		return func(field Field) bool {
			text := strings.TrimSpace(field.DisplayText())
			if text == "" || bound.text == "" {
				return false
			}
			cmp := bound.compare(field.Value, text, now)
			switch p.Op {
			case "gt":
				return cmp > 0
			case "gte":
				return cmp >= 0
			case "lt":
				return cmp < 0
			default:
				return cmp <= 0
			}
		}
	case "between", "not_between":
		min, max, valid := rangeBounds(p.Value)
		lower, upper := newFilterBound(min, false, now), newFilterBound(max, true, now)
		return func(field Field) bool {
			text := strings.TrimSpace(field.DisplayText())
			if !valid || text == "" {
				return false
			}
			within := (min == "" || lower.compare(field.Value, text, now) >= 0) &&
				(max == "" || upper.compare(field.Value, text, now) <= 0)
			return within == (p.Op == "between")
		}
	case "in", "not_in":
		members := filterSet(p.Value)
		return func(field Field) bool {
			text := strings.TrimSpace(field.DisplayText())
			if text == "" {
				return p.Op == "in" && slices.Contains(members, "")
			}
			for _, member := range members {
				if member != "" && (field.matchesValue(member) || strings.EqualFold(text, member)) {
					return p.Op == "in"
				}
			}
			return p.Op == "not_in"
		}
	case "like", "not_like":
		match := likeMatcher(p.Value)
		return func(field Field) bool { return match(field.DisplayText()) == (p.Op == "like") }
	default:
		return func(Field) bool { return false }
	}
}

func filterSet(value string) (members []string) {
	for _, member := range strings.Split(setContents(value), ",") {
		member = strings.TrimSpace(member)
		switch member {
		case "":
		case `""`, `''`:
			members = append(members, "")
		default:
			members = append(members, member)
		}
	}
	return members
}

func setContents(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "(") && strings.HasSuffix(value, ")") {
		value = value[1 : len(value)-1]
	}
	return value
}

func likeMatcher(value string) func(string) bool {
	var regex strings.Builder
	regex.WriteString("(?is)^")
	runes := []rune(value)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '%':
			regex.WriteString(".*")
		case '_':
			regex.WriteByte('.')
		case '\\':
			if i+1 < len(runes) && strings.ContainsRune(`%_\`, runes[i+1]) {
				i++
				r = runes[i]
			}
			regex.WriteString(regexp.QuoteMeta(string(r)))
		default:
			regex.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	regex.WriteByte('$')
	pattern, err := regexp.Compile(regex.String())
	if err != nil {
		return func(string) bool { return false }
	}
	return pattern.MatchString
}

type filterBound struct {
	text   string
	number *big.Rat
	date   time.Time
	isDate bool
}

func newFilterBound(value string, endOfDay bool, now time.Time) filterBound {
	text := strings.TrimSpace(value)
	date, day, ok := filterDate(text, now)
	if day && endOfDay {
		date = date.AddDate(0, 0, 1).Add(-time.Nanosecond)
	}
	return filterBound{text: text, number: filterNumber(text), date: date, isDate: ok}
}

func (b filterBound) compare(value any, text string, now time.Time) int {
	if b.number != nil {
		if number := filterNumber(text); number != nil {
			return number.Cmp(b.number)
		}
	}
	if b.isDate {
		if date, ok := value.(time.Time); ok {
			return date.Compare(b.date)
		}
		if date, _, ok := filterDate(text, now); ok {
			return date.Compare(b.date)
		}
	}
	return strings.Compare(strings.ToLower(text), strings.ToLower(b.text))
}

func filterNumber(text string) *big.Rat {
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
		return nil
	}
	// Keep adjacent int64 values distinct during comparison.
	rational, _ := new(big.Rat).SetString(text)
	return rational
}

func parseAbsoluteDate(text string) (date time.Time, day, valid bool) {
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly, "2006-01-02 15:04"} {
		if date, err := time.Parse(layout, text); err == nil {
			return date, layout == time.DateOnly, true
		}
	}
	return time.Time{}, false, false
}

func filterDate(text string, now time.Time) (date time.Time, day, valid bool) {
	if date, day, ok := parseAbsoluteDate(text); ok {
		return date, day, true
	}
	if strings.EqualFold(text, "today") {
		return now.UTC().Truncate(24 * time.Hour), true, true
	}
	if !strings.HasPrefix(text, "-") && !strings.HasPrefix(text, "+") {
		return time.Time{}, false, false
	}
	if days, found := strings.CutSuffix(text, "d"); found {
		if amount, err := time.ParseDuration(days + "h"); err == nil &&
			amount >= math.MinInt64/24 && amount <= math.MaxInt64/24 {
			return now.Add(amount * 24), false, true
		}
	}
	if duration, err := time.ParseDuration(text); err == nil {
		return now.Add(duration), false, true
	}
	return time.Time{}, false, false
}
