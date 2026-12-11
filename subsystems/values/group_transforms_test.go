package values

import (
	"slices"
	"testing"
	"time"
)

func TestGroupExprParseAndFormat(t *testing.T) {
	for _, tc := range []struct{ expr, fn, field, formatted string }{
		{"project", "", "project", "project"},
		{"workStatus", "", "workStatus", "workStatus"},
		{"promptedAt", "", "promptedAt", "promptedAt"},
		{"date(promptedAt)", "date", "promptedAt", "date(promptedAt)"},
		{"week(updatedAt)", "week", "updatedAt", "week(updatedAt)"},
		{"month(createdAt)", "month", "createdAt", "month(createdAt)"},
		{"year(createdAt)", "year", "createdAt", "year(createdAt)"},
		{"hour(promptedAt)", "hour", "promptedAt", "hour(promptedAt)"},
		{"relative(promptedAt)", "relative", "promptedAt", "relative(promptedAt)"},
		{"exact(promptedAt)", "exact", "promptedAt", "promptedAt"},
		{"  date( promptedAt ) ", "date", "promptedAt", "date(promptedAt)"},
		{"date(promptedAt", "", "date(promptedAt", "date(promptedAt"},
		{"", "", "", ""},
	} {
		fn, field := ParseGroupExpr(tc.expr)
		if fn != tc.fn || field != tc.field || FormatGroupExpr(fn, field) != tc.formatted {
			t.Errorf("parse/format %q = (%q, %q, %q), want (%q, %q, %q)", tc.expr, fn, field,
				FormatGroupExpr(fn, field), tc.fn, tc.field, tc.formatted)
		}
	}
}

func TestGroupTransformBuckets(t *testing.T) {
	now := time.Date(2026, time.December, 11, 20, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		fn    string
		value any
		want  string
	}{
		{"date", "2026-12-11T18:01:12.123456789-05:00", "2026-12-11"},
		{"date", "2026-12-11T22:21:00-05:00", "2026-12-12"},
		{"date", "2026-12-11", "2026-12-11"},
		{"date", "0001-01-01", "0001-01-01"},
		{"date", now, "2026-12-11"},
		{"week", "2026-12-11", "2026-W50"},
		{"week", "2027-01-01", "2026-W53"},
		{"month", "2026-12-11", "2026-12"},
		{"year", "2026-12-11", "2026"},
		{"hour", "2026-12-11 17:54", "2026-12-11 17:00"},
		{"relative", "2026-12-11T17:00:00Z", "Today"},
		{"relative", now, "Today"},
		{"relative", "2026-12-10", "Yesterday"},
		{"relative", "2026-12-07", "This week"},
		{"relative", "2026-12-06", "This month"},
		{"relative", "2026-11-30", "Earlier"},
		{"relative", "2026-12-12", "Upcoming"},
		{"relative", now.Add(time.Minute), "Upcoming"},
		{"exact", "2026-12-11T17:54:00Z", "2026-12-11T17:54:00Z"},
		{"", "work in progress", "work in progress"},
		{"date", "", "(none)"},
		{"date", nil, "(none)"},
		{"date", "unparseable", "(none)"},
		{"date", "today", "(none)"},
		{"exact", nil, "(none)"},
		{"mystery", "2026-12-11", "(none)"},
	} {
		if got := groupLabel(tc.fn, Field{Value: tc.value}, now); got != tc.want {
			t.Errorf("%s(%v) = %q, want %q", tc.fn, tc.value, got, tc.want)
		}
	}
}

func TestIsDateField(t *testing.T) {
	for _, field := range []Field{
		{Kind: FieldDate}, {Kind: FieldTime}, {Name: "snoozedUntil"},
		{Name: "promptedAt"}, {Name: "acceptedAt", Kind: FieldText},
	} {
		if !IsDateField(field) {
			t.Errorf("%#v should offer date transforms", field)
		}
	}
	if IsDateField(Field{Name: "project", Kind: FieldRef}) {
		t.Error("project reference should use exact grouping")
	}
}

func TestRecordSetGroupByDate(t *testing.T) {
	items := NewRecordSet([]Record{
		NewRecord(Ref{Kind: "pane", ID: "first"}, Schema{}, Map{"promptedAt": "2026-12-11T18:34:22Z"}, nil, nil),
		NewRecord(Ref{Kind: "pane", ID: "second"}, Schema{}, Map{"promptedAt": "2026-12-10"}, nil, nil),
		NewRecord(Ref{Kind: "pane", ID: "third"}, Schema{}, Map{"promptedAt": "2026-12-11 17:00"}, nil, nil),
		NewRecord(Ref{Kind: "pane", ID: "fourth"}, Schema{}, nil, nil, nil),
		NewRecord(Ref{Kind: "pane", ID: "fifth"}, Schema{}, Map{"promptedAt": "invalid"}, nil, nil),
	}, nil)
	byDay := items.GroupBy("date(promptedAt)")
	var labels, members []string
	for _, group := range byDay {
		labels = append(labels, group.Label)
		for _, record := range group.Items.Items() {
			members = append(members, record.Ref().ID)
		}
	}
	if want := []string{"2026-12-11", "2026-12-10", "(none)"}; !slices.Equal(labels, want) {
		t.Errorf("date group labels = %v, want %v", labels, want)
	}
	if want := []string{"first", "third", "second", "fourth", "fifth"}; !slices.Equal(members, want) {
		t.Errorf("date group members = %v, want %v", members, want)
	}
	byExact := items.GroupBy("promptedAt")
	if len(byExact) != 5 || byExact[0].Label != "2026-12-11T18:34:22Z" {
		t.Fatalf("plain field lost exact grouping: %v", byExact)
	}

	nav := NewNav("Panes", items).GroupBy("date(promptedAt)")
	if nav.GroupField() != "date(promptedAt)" || len(nav.Groups()) != 3 || nav.Groups()[0].Items.Len() != 2 {
		t.Fatalf("Nav.GroupBy failed to project date buckets: %s, %v", nav.GroupField(), nav.Groups())
	}
}

func TestGroupTransformPageOrderUsesPropertyNames(t *testing.T) {
	nav := NewNav("Panes", RecordSet{}).WithQueryDefaults(
		nil,
		[]SortRule{{Field: "promptedAt", Desc: true}, {Field: "title"}},
		[]string{"project", "date(promptedAt)", "hour(promptedAt)"},
	)
	want := []SortRule{{Field: "project"}, {Field: "promptedAt", Desc: true}, {Field: "title"}}
	if got := nav.pageOrder(); !slices.Equal(got, want) {
		t.Fatalf("page order = %+v, want %+v", got, want)
	}
}
