package actions

import (
	"maps"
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

func bindingAvailabilityWith(path []values.Capable, settings values.SettingsReader, mode string, candidate func(values.BindingRule) bool) func(values.BindingRule) bool {
	var (
		factsLoaded bool
		facts       values.Map
	)
	loadFacts := func() values.Map {
		if !factsLoaded {
			env := values.Map{}
			for _, subject := range slices.Backward(path) {
				if source, ok := subject.(interface{ BindingFacts() values.Map }); ok {
					maps.Copy(env, source.BindingFacts())
				}
			}
			facts = values.Map{"facts": env}
			factsLoaded = true
		}
		return facts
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
		return err == nil && guard.Eval(loadFacts())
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
