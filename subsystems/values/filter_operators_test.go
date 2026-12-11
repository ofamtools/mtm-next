package values

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestRichPropertyPredicate(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, op, operand string
		field             any
		want              bool
	}{
		{"greater", "gt", "5", 10, true},
		{"strict greater", "gt", "5", 5, false},
		{"greater or equal", "gte", "10", int64(10), true},
		{"less", "lt", "10", "2", true},
		{"strict less", "lt", "5", 5, false},
		{"less or equal", "lte", "4.25", 4.25, true},
		{"int64 precision", "gt", "9007199254740992", int64(9007199254740993), true},
		{"number string", "gte", "1e1", "010.00", true},
		{"zero", "lte", "0", 0, true},
		{"missing number", "lt", "100", nil, false},
		{"blank number", "gt", "-1", "  ", false},
		{"string comparison", "lt", "banana", "Apple", true},
		{"string comparison inclusive", "gte", "apple", "APPLE", true},
		{"inclusive minimum", "between", "5..10", 5, true},
		{"inclusive maximum", "between", "5..10", 10, true},
		{"outside range", "between", "5..10", 11, false},
		{"range with minimum only", "between", "5..", 5, true},
		{"range with maximum only", "between", "..5", 5, true},
		{"range with maximum excludes higher", "between", "..5", 6, false},
		{"missing in range", "between", "5..", nil, false},
		{"invalid range", "between", "..", 5, false},
		{"not between", "not_between", "5..10", 11, true},
		{"not between excludes matches", "not_between", "5..10", 5, false},
		{"range start midnight", "between", "2026-12-01..2026-12-11", "2026-12-01T00:00:00Z", true},
		{"range end UTC day", "between", "2026-12-01..2026-12-11", "2026-12-12T00:59:59.999999999+01:00", true},
		{"range excludes next day", "between", "2026-12-01..2026-12-11", "2026-12-12T01:00:00+01:00", false},
		{"date minimum start", "gte", "2026-12-05", "2026-12-05T00:00:00Z", true},
		{"date minimum excludes prior UTC day", "gte", "2026-12-05", "2026-12-05T00:00:00+01:00", false},
		{"date maximum includes time", "lte", "2026-12-11", "2026-12-11 23:59", true},
		{"time value", "gt", "2026-12-12 11:59", now, true},
		{"relative days", "gte", "-7d", "2026-12-05T12:00:00Z", true},
		{"relative days exclude earlier", "gte", "-7d", "2026-12-05T11:59:59.999999999Z", false},
		{"relative hours", "lte", "-24h", "2026-12-11T12:00:00Z", true},
		{"today", "gte", "today", "2026-12-12", true},
		{"set", "in", "  ( alpha, BETA  ) ", "beta", true},
		{"set trim", "in", "alpha, BETA", " Beta ", true},
		{"set excludes other", "in", "alpha, beta", "gamma", false},
		{"empty explicitly in set", "in", `alpha, ""`, nil, true},
		{"empty implicit entries ignored", "in", "(alpha, ,beta)", "", false},
		{"false can be a member", "in", "false", false, true},
		{"not in includes other", "not_in", "alpha, beta", "Gamma", true},
		{"not in excludes members", "not_in", "(alpha, beta)", "ALPHA", false},
		{"not in excludes empty", "not_in", "alpha,beta", nil, false},
		{"like wildcard can be empty", "like", "v0.3.%", "V0.3.", true},
		{"like one rune", "like", "x_y", "x界y", true},
		{"like two runes", "like", "x_y", "x界界y", false},
		{"like escaped wildcard", "like", `50\%\_`, "50%_", true},
		{"like escaped wildcard excludes other", "like", `50\%`, "500", false},
		{"like literal regexp characters", "like", "%[draft](v0.3.%", "[draft](v0.3.2", true},
		{"like literal dot", "like", "v0.3.%", "v0x3.2", false},
		{"like matches whole string", "like", "draft", "a draft copy", false},
		{"like across newline", "like", "one%two", "one\ntwo", true},
		{"not like excludes match", "not_like", "%draft%", "a Draft copy", false},
		{"not like keeps other", "not_like", "%draft%", "published", true},
		{"neq", "neq", "foo", "FOO", false},
		{"default shorthand", "", ">5", 6, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := PropertyPredicate{Op: tc.op, Value: tc.operand}
			if got := p.matcher(now)(Field{Value: tc.field}); got != tc.want {
				t.Errorf("%v %s %q = %t, want %t", tc.field, tc.op, tc.operand, got, tc.want)
			}
		})
	}
}

func TestRichInlineQuery(t *testing.T) {
	rows := NewRecordSet([]Record{
		NewRecord(Ref{Kind: "test", ID: "a"}, Schema{}, Map{"occurrences": 5, "updatedAt": "2026-12-01T00:00:00Z", "workStatus": "active", "title": "v0.3.1"}, nil, nil),
		NewRecord(Ref{Kind: "test", ID: "b"}, Schema{}, Map{"occurrences": 10, "updatedAt": "2026-12-11T23:59:00Z", "workStatus": "review", "title": "v0.3.8 draft"}, nil, nil),
		NewRecord(Ref{Kind: "test", ID: "c"}, Schema{}, Map{"occurrences": 12, "updatedAt": "2026-12-12T00:00:00Z", "workStatus": "done", "title": "foo"}, nil, nil),
		NewRecord(Ref{Kind: "test", ID: "d"}, Schema{}, Map{"title": "one..two"}, nil, nil),
	}, nil)
	for _, tc := range []struct {
		query, label string
		ids          []string
	}{
		{"occurrences:>5", "occurrences>5", []string{"b", "c"}},
		{"occurrences:>=10", "occurrences>=10", []string{"b", "c"}},
		{"occurrences:<10", "occurrences<10", []string{"a"}},
		{"occurrences:<=10", "occurrences<=10", []string{"a", "b"}},
		{"occurrences:1..10", "occurrences 1..10", []string{"a", "b"}},
		{"updatedAt:>=2026-12-05", "updatedAt>=2026-12-05", []string{"b", "c"}},
		{`updatedAt:>="2026-12-11 23:59"`, "updatedAt>=2026-12-11 23:59", []string{"b", "c"}},
		{"updatedAt:2026-12-01..2026-12-11", "updatedAt 2026-12-01..2026-12-11", []string{"a", "b"}},
		{"workStatus:in(active, review)", "workStatus in (active,review)", []string{"a", "b"}},
		{"workStatus:not_in(done,cancelled)", "workStatus not in (done,cancelled)", []string{"a", "b"}},
		{"title:like(v0.3.%)", "title like v0.3.%", []string{"a", "b"}},
		{"title:not_like(% draft%)", "title not like % draft%", []string{"a", "c", "d"}},
		{"title:!=foo", "title!=foo", []string{"a", "b", "d"}},
		{`title:"one..two"`, "title=one..two", []string{"d"}},
		{"workStatus:in(active, review) draft", "workStatus in (active,review)", []string{"b"}},
		{"draft workStatus:in(active, review)", "workStatus in (active,review)", []string{"b"}},
		{`title:like( "v0.3.8 draft" )`, "title like v0.3.8 draft", []string{"b"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			spec := FilterSpec{Query: tc.query}
			predicates := spec.PropertyPredicates(rows.AllFields())
			if len(predicates) != 1 || FormatFilterPredicate(predicates[0]) != tc.label {
				t.Fatalf("predicates = %+v, want %q", predicates, tc.label)
			}
			var ids []string
			for _, row := range rows.Filter(spec).Items() {
				ids = append(ids, row.Ref().ID)
			}
			if !slices.Equal(ids, tc.ids) {
				t.Errorf("rows = %v, want %v", ids, tc.ids)
			}
		})
	}
}

func TestRichFilterSpecStructuredJSON(t *testing.T) {
	spec := (FilterSpec{}).WithPredicate(PropertyPredicate{Field: "number", Op: "gte", Value: "5"}).
		WithRules([]FilterRule{
			{Field: "title", Alternatives: []PropertyPredicate{{Op: "pattern", Value: "like(v0.3.%)"}}},
			{Field: "status", Or: true, Alternatives: []PropertyPredicate{{Op: "in", Value: "ready,review"}}},
		})
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var decoded FilterSpec
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !spec.equivalent(decoded) {
		t.Fatalf("round trip changed filter: %s", raw)
	}
	rows := NewRecordSet([]Record{
		NewRecord(Ref{Kind: "test", ID: "a"}, Schema{}, Map{"number": 5, "title": "v0.3.1"}, nil, nil),
		NewRecord(Ref{Kind: "test", ID: "b"}, Schema{}, Map{"number": 6, "status": "review"}, nil, nil),
		NewRecord(Ref{Kind: "test", ID: "c"}, Schema{}, Map{"number": 4, "title": "v0.3.1"}, nil, nil),
		NewRecord(Ref{Kind: "test", ID: "d"}, Schema{}, Map{"number": 6, "status": "done", "title": "v0.4.0"}, nil, nil),
	}, nil)
	got := rows.Filter(decoded).Items()
	if len(got) != 2 || got[0].Ref().ID != "a" || got[1].Ref().ID != "b" {
		t.Fatalf("structured filter matched %+v", got)
	}
}
