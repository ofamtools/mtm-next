package ui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func swatchStatuses(groups ...any) []string {
	var statuses []string
	for i := 0; i < len(groups); i += 2 {
		for range groups[i+1].(int) {
			statuses = append(statuses, groups[i].(string))
		}
	}
	return statuses
}

func swatchRecords(statuses []string) []values.Record {
	items := make([]values.Record, len(statuses))
	for i, status := range statuses {
		items[i] = values.NewRecord(values.Ref{Kind: "item", ID: fmt.Sprint(i)}, values.Schema{}, values.Map{"status": status}, nil, nil)
	}
	return items
}

func TestSwatchConsecutiveCompaction(t *testing.T) {
	tests := []struct {
		name     string
		statuses []string
		params   values.Map
		want     []string
		hidden   int
	}{
		{"within budget", swatchStatuses("done", 10), nil, swatchStatuses("done", 10), 0},
		{"long run", swatchStatuses("done", 42), nil, []string{"done", "...40...", "done"}, 40},
		{"active transitions", swatchStatuses("done", 20, "running", 1, "review", 1, "done", 15, "parked", 1), nil, []string{"done", "...18...", "done", "running", "review", "done", "...13...", "done", "parked"}, 31},
		{"alternating", []string{"running", "review", "parked", "running", "review", "parked", "running", "review", "parked", "running", "review", "parked"}, nil, []string{"running", "review", "parked", "running", "review", "parked", "running", "review", "parked", "running", "review", "parked"}, 0},
		{"stop at budget", swatchStatuses("done", 12, "running", 1, "done", 3), nil, []string{"done", "...10...", "done", "running", "done", "done", "done"}, 10},
		{"earliest tie", swatchStatuses("done", 4, "running", 1, "review", 4), values.Map{"maxItems": 8}, []string{"done", "...2...", "done", "running", "review", "review", "review", "review"}, 2},
		{"length three", swatchStatuses("done", 3), values.Map{"maxItems": 1}, []string{"done", "done", "done"}, 0},
		{"normalized", []string{" DONE ", "done", "Done", "done"}, values.Map{"maxItems": 3}, []string{"done", "...2...", "done"}, 2},
		{"none", swatchStatuses("done", 12), values.Map{"compactMode": "none"}, swatchStatuses("done", 12), 0},
		{"zero maximum", swatchStatuses("done", 12), values.Map{"maxItems": 0}, swatchStatuses("done", 12), 0},
		{"negative maximum", swatchStatuses("done", 12), values.Map{"maxItems": -1}, swatchStatuses("done", 12), 0},
		{"mode precedence", swatchStatuses("done", 12), values.Map{"compactMode": "runs", "swatchStripCompactMode": "none"}, swatchStatuses("done", 12), 0},
		{"max precedence", swatchStatuses("done", 12), values.Map{"maxItems": 1, "swatchStripMaxItems": 0}, swatchStatuses("done", 12), 0},
		{"middle", swatchStatuses("done", 12), values.Map{"swatchStripCompactMode": "middle"}, []string{"done", "done", "done", "done", "...4...", "done", "done", "done", "done"}, 4},
		{"empty", nil, nil, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := values.Map{"glyphMap": values.Map{"running": "▶", "review": "◈", "parked": "‖"}}
			for k, v := range tt.params {
				params[k] = v
			}
			runs, shown, hidden := swatchStripRuns(swatchRecords(tt.statuses), values.ViewInput{Params: params}, "status", "status.")
			var got []string
			for i, run := range runs {
				if i%2 == 1 {
					if run.Text != " " || run.Bg != "" {
						t.Fatalf("gap = %+v", run)
					}
					continue
				}
				if run.Bg != "" {
					status := strings.TrimPrefix(run.Bg, "status.")
					got = append(got, status)
					glyph := map[string]string{"running": "▶", "review": "◈", "parked": "‖"}[status]
					if glyph != "" && (run.Text != " "+glyph+" " || run.Tone != "swatch.glyph") {
						t.Fatalf("active swatch = %+v", run)
					}
				} else {
					got = append(got, run.Text)
					if run.Tone != "muted" {
						t.Fatalf("overflow = %+v", run)
					}
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tokens = %v, want %v", got, tt.want)
			}
			if hidden != tt.hidden || shown+hidden != len(tt.statuses) {
				t.Errorf("shown=%d hidden=%d total=%d", shown, hidden, len(tt.statuses))
			}
		})
	}
}

func TestSwatchOverflowFormatting(t *testing.T) {
	for _, format := range []string{"+%d", "more"} {
		runs, shown, hidden := swatchStripRuns(swatchRecords(swatchStatuses("done", 42)), values.ViewInput{Params: values.Map{"gap": "", "overflowFormat": format, "overflowTone": "warning"}}, "status", "")
		want := "more"
		if format == "+%d" {
			want = "+40"
		}
		if len(runs) != 3 || runs[1].Text != want || runs[1].Tone != "warning" || shown != 2 || hidden != 40 {
			t.Fatalf("runs=%+v shown=%d hidden=%d", runs, shown, hidden)
		}
	}
}

func TestSwatchSettingsAndSurfaces(t *testing.T) {
	for _, mode := range []string{"runs", "middle", "none"} {
		t.Run(mode, func(t *testing.T) {
			snapshot := buildSettingsSnapshot(mapSettings{"ui.swatchStripCompactMode": mode}, 0, false)
			params := snapshot.baseParams
			if params["swatchStripCompactMode"] != mode {
				t.Fatalf("snapshot = %#v", params)
			}
			g := newFakeGraph()
			g.add("item", "root", values.Map{"title": "Root"})
			parent := load(t, g, "item", "root")
			for i := range 42 {
				g.add("item", fmt.Sprintf("%02d", i), values.Map{"status": "done", "parent": parent.Ref()})
			}
			params["parentField"] = "parent"
			node, err := buildSwatchStrip(values.ViewInput{Record: &parent, Params: params})
			if err != nil {
				t.Fatal(err)
			}
			shown, hidden := 2, 40
			if mode == "middle" {
				shown, hidden = 8, 34
			}
			if mode == "none" {
				shown, hidden = 42, 0
			}
			want := map[string]any{"shown": shown, "hidden": hidden, "total": 42, "shownCount": shown, "hiddenCount": hidden, "swatchCount": 42, "compactMode": mode}
			for k, v := range want {
				if node.Facts[k] != v {
					t.Errorf("fact %s=%v, want %v", k, node.Facts[k], v)
				}
			}
			set := values.NewRecordSet(swatchRecords(swatchStatuses("done", 42)), nil)
			params["headerRelatedStatusField"] = "status"
			header, err := buildRecordHeader(values.ViewInput{Record: &parent, Set: &set, Params: params})
			if err != nil {
				t.Fatal(err)
			}
			headerRuns := header.Children[0].Props["runs"].([]ochazukeui.InlineRun)
			if !reflect.DeepEqual(headerRuns[2:], node.Props["runs"]) {
				t.Fatalf("header and primitive differ: %+v / %+v", headerRuns, node.Props["runs"])
			}
		})
	}
}
