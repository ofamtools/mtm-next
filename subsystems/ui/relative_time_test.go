package ui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestFormatRelativeTime(t *testing.T) {
	now := time.Date(2026, 12, 11, 17, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		age          time.Duration
		past, future string
	}{
		{0, "just now", "just now"}, {59 * time.Second, "just now", "just now"},
		{time.Minute, "1m ago", "in 1m"}, {5 * time.Minute, "5m ago", "in 5m"},
		{59 * time.Minute, "59m ago", "in 59m"}, {time.Hour, "1h ago", "in 1h"},
		{23 * time.Hour, "23h ago", "in 23h"}, {24 * time.Hour, "yesterday", "tomorrow"},
		{47 * time.Hour, "yesterday", "tomorrow"}, {48 * time.Hour, "2d ago", "in 2d"},
		{3 * 24 * time.Hour, "3d ago", "in 3d"}, {6 * 24 * time.Hour, "6d ago", "in 6d"},
		{7 * 24 * time.Hour, "1w ago", "in 1w"}, {29 * 24 * time.Hour, "4w ago", "in 4w"},
		{30 * 24 * time.Hour, "1mo ago", "in 1mo"}, {364 * 24 * time.Hour, "12mo ago", "in 12mo"},
		{365 * 24 * time.Hour, "1y ago", "in 1y"}, {730 * 24 * time.Hour, "2y ago", "in 2y"},
	} {
		for _, future := range []bool{false, true} {
			delta, want := -tc.age, tc.past
			if future {
				delta, want = tc.age, tc.future
			}
			raw := now.Add(delta).Format(time.RFC3339Nano)
			if got, ok := FormatRelativeTime(raw, now); !ok || got != want {
				t.Errorf("%s: %q, %t; want %q", raw, got, ok, want)
			}
		}
	}
	for _, raw := range []string{"2026-12-11 17:26", "2026-12-11T12:26:00-05:00", "2026-12-11T17:26:00.000000001Z"} {
		want := "4m ago"
		if strings.Contains(raw, ".000") {
			want = "3m ago"
		}
		if got, ok := FormatRelativeTime(raw, now); !ok || got != want {
			t.Errorf("format %q = %q, %t", raw, got, ok)
		}
	}
	for _, raw := range []string{"", "hello", "2026-13-11T12:00:00Z", "2026-12-11", "2026-12-11T25:00:00Z"} {
		if got, ok := FormatRelativeTime(raw, now); ok || got != raw {
			t.Errorf("invalid %q = %q, %t", raw, got, ok)
		}
	}
}

func TestRelativeTimestampSurfacesPreserveRawValues(t *testing.T) {
	now := time.Date(2026, 12, 11, 17, 30, 0, 0, time.UTC)
	raw := now.Add(-4 * time.Minute).Format(time.RFC3339)
	schema := values.Schema{Kind: "event", Fields: []values.Field{
		{Name: "title", Kind: values.FieldText}, {Name: "customTime", Kind: values.FieldTime},
		{Name: "literal", Kind: values.FieldText},
	}, Presentation: &values.NounPresentation{}}
	timestampFields := []string{"customTime", "createdAt", "updatedAt", "promptedAt", "readAt", "snoozedUntil"}
	for _, name := range timestampFields[1:] {
		schema.Fields = append(schema.Fields, values.Field{Name: name, Kind: values.FieldTime})
	}
	for _, enabled := range []bool{true, false} {
		rawFields := values.Map{"title": "Event", "literal": raw}
		for _, name := range timestampFields {
			rawFields[name] = raw
		}
		rec := values.NewRecord(values.Ref{Kind: "event", ID: "e1"}, schema, rawFields, nil, nil)
		set := values.NewRecordSet([]values.Record{rec}, nil)
		nav := values.NewNav("Events", set)
		params := values.Map{"timeRelative": enabled, "now": now, "columns": append(append([]string{}, timestampFields...), "literal"), "expandAll": true}
		in := values.ViewInput{Record: &rec, Nav: &nav, Params: params}
		views := NewViewRegistry(nil)
		want := raw
		if enabled {
			want = "4m ago"
		}
		table, err := views.Build("table", in)
		if err != nil {
			t.Fatal(err)
		}
		cells := table.Props["rows"].([]ochazukeui.TableRowSpec)[0].Cells
		for i, name := range timestampFields {
			if cells[i] != want {
				t.Errorf("table relative=%t %s=%v, want %q", enabled, name, cells[i], want)
			}
		}
		if cells[len(timestampFields)] != raw {
			t.Errorf("literal timestamp text changed: %v", cells)
		}
		for _, view := range []string{"cards", "show"} {
			node, err := views.Build(view, in)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(timestampNodeText(node), want) {
				t.Errorf("%s relative=%t missing %q: %s", view, enabled, want, timestampNodeText(node))
			}
		}
		display := timestampDisplayFromParams(params)
		spec := values.CardSpec{MetaFields: []string{"customTime"}}
		for name, nodes := range map[string][]ochazukeui.ViewNode{
			"front":    buildFrontFaceCardBody("card", rec, spec, "accent", 4, nil, false, display),
			"back":     buildBackFaceCardBody("card", rec, spec, 1, 6, nil, false, display),
			"expanded": buildExpandedCardBody("card", rec, display),
		} {
			if text := timestampNodeText(ochazukeui.ViewNode{Children: nodes}); !strings.Contains(text, want) {
				t.Errorf("%s relative=%t missing %q: %s", name, enabled, want, text)
			}
		}
		rows := sectionRows{id: "nav", time: display}
		rows.add("Event", "text", true)
		rows.record(rec, []string{"customTime"})
		if got := timestampNodeText(rows.nodes[0]); !strings.Contains(got, want) {
			t.Errorf("summary = %q", got)
		}
		edit, err := buildEdit(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := edit.Props["values"].(map[string]any)["customTime"]; got != raw {
			t.Errorf("edit = %v", got)
		}
		if rec.Field("customTime").Value != raw {
			t.Fatal("raw record mutated")
		}
	}
}

func timestampNodeText(node ochazukeui.ViewNode) string {
	var out strings.Builder
	if text, ok := node.Props["text"].(string); ok {
		out.WriteString(text)
	}
	if runs, ok := node.Props["runs"].([]ochazukeui.InlineRun); ok {
		for _, run := range runs {
			out.WriteString(run.Text)
			out.WriteString(run.Label)
		}
	}
	for _, child := range node.Children {
		out.WriteString(timestampNodeText(child))
	}
	return out.String()
}

func TestStandardTimestampSchemaMetadata(t *testing.T) {
	type fieldMetadata struct{ Name, ShowFormat string }
	for _, tc := range []struct {
		path      string
		names     []string
		universal bool
	}{
		{"../../data/universal_fields.json", []string{"createdAt", "updatedAt", "snoozedUntil"}, true},
		{"../../data/nouns/pane.json", []string{"promptedAt"}, false},
		{"../../data/nouns/task.json", []string{"readAt"}, false},
		{"../../data/nouns/note.json", []string{"readAt"}, false},
		{"../../data/nouns/message.json", []string{"readAt"}, false},
	} {
		raw, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		var fields []fieldMetadata
		if tc.universal {
			err = json.Unmarshal(raw, &fields)
		} else {
			var schema struct{ Fields []fieldMetadata }
			err = json.Unmarshal(raw, &schema)
			fields = schema.Fields
		}
		if err != nil {
			t.Fatal(err)
		}
		formats := map[string]string{}
		for _, field := range fields {
			formats[field.Name] = field.ShowFormat
		}
		for _, name := range tc.names {
			if got := formats[name]; got != "time" {
				t.Errorf("%s %s showFormat=%q, want time", tc.path, name, got)
			}
		}
	}
}
