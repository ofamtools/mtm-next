package actions

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
)

type cachedGuard struct {
	expr expr.Expr
	err  error
}

var (
	guardCache     sync.Map // map[string]cachedGuard
	guardParseFunc = expr.Parse
)

func parseBindingGuard(source string) (expr.Expr, error) {
	if cached, ok := guardCache.Load(source); ok {
		entry := cached.(cachedGuard)
		return entry.expr, entry.err
	}
	parsed, err := guardParseFunc(source)
	actual, _ := guardCache.LoadOrStore(source, cachedGuard{expr: parsed, err: err})
	entry := actual.(cachedGuard)
	return entry.expr, entry.err
}

func bindingAvailability(path []values.Capable, candidate func(values.BindingRule) bool) func(values.BindingRule) bool {
	return bindingAvailabilityWith(path, pathSettings(path), focusedMode(path), candidate)
}

func bindingAvailabilityWith(path []values.Capable, settings values.SettingsReader, mode string, candidate func(values.BindingRule) bool, events ...values.Map) func(values.BindingRule) bool {
	event := values.Map{"bindingReplay": false, "key": "", "text": ""}
	for _, fields := range events {
		maps.Copy(event, fields)
	}
	loaded := make(map[int]values.Map)
	loadFacts := func(expression string) values.Map {
		env := values.Map{}
		names, all := guardFactNames(expression)
		if all || len(names) > 0 {
			for i := len(path) - 1; i >= 0; i-- {
				subject := path[i]
				if described, ok := subject.(interface{ BindingFactNames() ([]string, bool) }); ok && !all {
					possible, known := described.BindingFactNames()
					if known && !slices.ContainsFunc(possible, func(name string) bool { return slices.Contains(names, name) }) {
						continue
					}
				}
				facts, cached := loaded[i]
				if !cached {
					if source, ok := subject.(interface{ BindingFacts() values.Map }); ok {
						facts = source.BindingFacts()
					}
					loaded[i] = facts
				}
				maps.Copy(env, facts)
			}
		}
		return values.Map{"facts": env, "event": event}
	}
	return func(rule values.BindingRule) bool {
		if !bindingSettingEnabled(rule.IfSetting, settings) {
			return false
		}
		if rule.When == "" {
			return true
		}
		if slices.Contains(rule.ExceptModes, mode) || candidate != nil && !candidate(rule) {
			return false
		}
		guard, err := parseBindingGuard(rule.When)
		return err == nil && guard.Eval(loadFacts(rule.When))
	}
}

func bindingSettingEnabled(condition string, settings values.SettingsReader) bool {
	if condition == "" {
		return true
	}
	key, inverse := strings.CutPrefix(condition, "!")
	enabled := settings == nil || settings.Bool(key, true)
	return enabled != inverse
}

// Only fixed-key guards that can affect the current dispatch read runtime
// facts. Classes and row-derived keys are resolved by the normal builder.
func bindingCandidate(key string, prefix []string) func(values.BindingRule) bool {
	return func(rule values.BindingRule) bool {
		if len(rule.Keys) == 0 || rule.Keys[0] == key {
			return true
		}
		return len(rule.Keys) > len(prefix) && slices.Equal(rule.Keys[:len(prefix)], prefix) &&
			rule.Keys[len(prefix)] == key
	}
}

var factReference = regexp.MustCompile(`\bfacts(?:\.([[:alnum:]_]+))?`)

// guardFactNames conservatively includes references inside literals too: extra
// reads are safe, while every actual identifier must retain its provider.
func guardFactNames(source string) (names []string, all bool) {
	// The current expression lexer uses ASCII identifiers. Conservatively read
	// all providers for non-ASCII syntax rather than truncate a future identifier.
	if strings.IndexFunc(source, func(r rune) bool { return r > 127 }) >= 0 {
		return nil, true
	}
	for _, match := range factReference.FindAllStringSubmatch(source, -1) {
		if match[1] == "" {
			return nil, true
		}
		if !slices.Contains(names, match[1]) {
			names = append(names, match[1])
		}
	}
	return names, false
}
