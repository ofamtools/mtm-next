package actions

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
)

type factSubject struct {
	ref   values.Ref
	noun  string
	mode  string
	facts values.Map
}

func (f factSubject) NounKind() string                  { return f.noun }
func (f factSubject) LocalMode() string                 { return f.mode }
func (f factSubject) Ref() values.Ref                   { return f.ref }
func (f factSubject) BindingFacts() values.Map          { return f.facts }
func (f factSubject) Capabilities() []values.Capability { return nil }

func TestBindingGuardsCacheParsedExpressions(t *testing.T) {
	// Reset cache entries used by this test so the parse count is deterministic.
	const (
		validExpr   = `facts.cachedGuardTestFlag == "ready"`
		invalidExpr = `facts.cachedGuardBroken == (`
	)
	guardCache.Delete(validExpr)
	guardCache.Delete(invalidExpr)

	var parses atomic.Int64
	orig := guardParseFunc
	guardParseFunc = func(source string) (expr.Expr, error) {
		parses.Add(1)
		return orig(source)
	}
	t.Cleanup(func() {
		guardParseFunc = orig
		guardCache.Delete(validExpr)
		guardCache.Delete(invalidExpr)
	})

	readyPath := []values.Capable{factSubject{
		ref: values.Ref{Kind: "list", ID: "l1"}, noun: "list", mode: "browse",
		facts: values.Map{"cachedGuardTestFlag": "ready"},
	}}
	idlePath := []values.Capable{factSubject{
		ref: values.Ref{Kind: "list", ID: "l1"}, noun: "list", mode: "browse",
		facts: values.Map{"cachedGuardTestFlag": "idle"},
	}}
	rule := values.BindingRule{Keys: []string{"x"}, When: validExpr}
	badRule := values.BindingRule{Keys: []string{"y"}, When: invalidExpr}

	for range 20 {
		if !bindingAvailability(readyPath, nil)(rule) {
			t.Fatal("valid cached guard should evaluate true for ready facts")
		}
		if bindingAvailability(idlePath, nil)(rule) {
			t.Fatal("valid cached guard should evaluate false for idle facts")
		}
		if bindingAvailability(readyPath, nil)(badRule) {
			t.Fatal("invalid guard should evaluate false")
		}
	}
	if got := parses.Load(); got != 2 {
		t.Fatalf("expr.Parse called %d times across 60 evaluations, want 2 (1 valid + 1 invalid)", got)
	}

	// Verify concurrent evaluations under -race hit the cache with zero extra parses.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				if !bindingAvailability(readyPath, nil)(rule) {
					t.Error("concurrent guard evaluation returned false")
				}
			}
		}()
	}
	wg.Wait()
	if got := parses.Load(); got != 2 {
		t.Fatalf("concurrent evaluations triggered extra parses: got %d, want 2", got)
	}
}

type countedFactSubject struct {
	factSubject
	reads *int
}

func (s countedFactSubject) BindingFactNames() ([]string, bool) { return []string{"expensive"}, true }
func (s countedFactSubject) BindingFacts() values.Map           { *s.reads++; return s.facts }

func TestBindingGuardsReadOnlyRequestedProviders(t *testing.T) {
	reads := 0
	subject := countedFactSubject{factSubject: factSubject{facts: values.Map{"expensive": true}}, reads: &reads}
	available := bindingAvailabilityWith([]values.Capable{subject, factSubject{facts: values.Map{"hasTypeBuffer": false}}}, nil, "", nil, values.Map{"bindingReplay": false})
	if !available(values.BindingRule{When: "!event.bindingReplay"}) || reads != 0 {
		t.Fatal("event guard read responder facts")
	}
	if available(values.BindingRule{When: "facts.hasTypeBuffer"}) || reads != 0 {
		t.Fatal("unrelated fact queried expensive provider")
	}
	for range 2 {
		if !available(values.BindingRule{When: "facts.expensive"}) {
			t.Fatal("requested fact unavailable")
		}
	}
	if reads != 1 {
		t.Fatalf("provider reads=%d, want one cached read", reads)
	}
}

func TestBindingGuardFactDemandIsConservative(t *testing.T) {
	for _, tc := range []struct {
		source string
		names  []string
		all    bool
	}{
		{source: "!event.bindingReplay"},
		{source: "facts.first && facts.second && facts.first", names: []string{"first", "second"}},
		{source: "facts.outer.inner", names: []string{"outer"}},
		{source: "facts . first", all: true},
		{source: `facts["first"]`, all: true},
		{source: "facts.someÜ", all: true},
		{source: "facts", all: true},
	} {
		names, all := guardFactNames(tc.source)
		if all != tc.all || !slices.Equal(names, tc.names) {
			t.Fatalf("%q demand=%v/all:%v, want %v/all:%v", tc.source, names, all, tc.names, tc.all)
		}
	}
}
