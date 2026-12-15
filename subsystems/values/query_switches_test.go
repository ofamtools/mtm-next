package values

import (
	"reflect"
	"testing"
)

func TestQuerySwitchPreservesDisjunction(t *testing.T) {
	a := EqualRule("kind", "task")
	b := EqualRule("kind", "lane")
	b.Or = true
	start := []FilterRule{a, b}

	running := EqualRule("status", "running")
	active := EqualRule("status", "active")
	rules := toggleQueryOption(start, running)
	rules = toggleQueryOption(rules, active)
	clauses := filterRuleClauses(rules)
	if len(clauses) != 2 {
		t.Fatalf("status switch changed the original disjunction: %+v", rules)
	}
	for i, clause := range clauses {
		if !hasQueryOption(clause, running) || !hasQueryOption(clause, active) || !sameFilterRule(clause[0], start[i]) {
			t.Fatalf("clause %d did not retain its original condition and both status choices: %+v", i, clause)
		}
	}
	rules = toggleQueryOption(rules, running)
	rules = toggleQueryOption(rules, active)
	if !reflect.DeepEqual(rules, start) {
		t.Fatalf("disabling both switches gave %+v, want %+v", rules, start)
	}
}
