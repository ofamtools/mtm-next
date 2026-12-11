package rendering

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

type glyphSettings values.Map

func (s glyphSettings) String(k, f string) string  { return values.Args(s).String(k, f) }
func (s glyphSettings) Bool(k string, f bool) bool { return values.Args(s).Bool(k, f) }
func (s glyphSettings) Int(k string, f int) int    { return values.Args(s).Int(k, f) }
func (s glyphSettings) Map(k string) values.Map    { m, _ := s[k].(map[string]any); return m }

func TestStatusGlyphDefaultsOverridesAndWidths(t *testing.T) {
	bytes, err := os.ReadFile("../config/defaults/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Key   string `json:"key"`
		Value any    `json:"value"`
	}
	if err = json.Unmarshal(bytes, &rows); err != nil {
		t.Fatal(err)
	}
	settings := glyphSettings{}
	for _, row := range rows {
		settings[row.Key] = row.Value
	}
	glyphs := settings.Map("status.glyphs")
	for _, status := range strings.Fields("running in_progress active needs_you review blocked waiting pending queued planned idle paused parked done completed answered merged failed error dead exited cancelled archived unread pinned starred snoozed") {
		glyph := StatusGlyph(settings, status)
		if glyph == "" || textCells(glyph) != 1 {
			t.Errorf("%s glyph %q width=%d", status, glyph, textCells(glyph))
		}
	}
	before, _ := json.Marshal(settings)
	if got := StatusGlyph(settings, " In-Progress "); got != "▶" {
		t.Fatalf("normalized=%q", got)
	}
	if got := StatusGlyph(settings, "custom"); got != "" {
		t.Fatalf("unknown glyph=%q", got)
	}
	after, _ := json.Marshal(settings)
	if string(before) != string(after) {
		t.Fatal("resolver mutated settings")
	}
	glyphs["running"] = "界"
	if got := StatusGlyph(settings, "running"); got != "界" || textCells(got) != 2 {
		t.Fatalf("custom wide glyph %q width=%d", got, textCells(got))
	}
	settings["ui.statusIcons"] = false
	if got := StatusGlyph(settings, "running"); got != "" {
		t.Fatalf("disabled=%q", got)
	}
	if got := statusLabel("running", "status.running", glyphs, false); got != "running" {
		t.Fatalf("lost text %q", got)
	}
	if got := statusLabel("★", "status.starred", glyphs, false); got != "" {
		t.Fatalf("symbol-only optout=%q", got)
	}
	if got := statusLabel("custom ★ text", "accent", glyphs, true); got != "custom ★ text" {
		t.Fatalf("non-status altered %q", got)
	}
}

func TestStatusGlyphRangesAndSlots(t *testing.T) {
	c := recordToneCompiler{glyphs: values.Map{"starred": "S", "archived": "A", "running": "界"}, statusIcons: true}
	spans := []ui.ToneSpan{{From: 0, To: 1, Tone: "status.starred"}, {From: 2, To: 3, Tone: "status.archived"}}
	before := append([]ui.ToneSpan(nil), spans...)
	text, shifted := c.glyphText("★ ▣", "", spans)
	if text != "S A" || !reflect.DeepEqual(spans, before) || shifted[1].From != 2 {
		t.Fatalf("text=%q spans=%+v", text, shifted)
	}
	c.statusIcons = false
	cleared, emptySpans := c.glyphText("★ ▣", "", spans)
	if cleared != " " || len(emptySpans) != 0 {
		t.Fatalf("disabled flags leaked ranges %q %+v", cleared, emptySpans)
	}
	c.statusIcons = true
	text, shifted = c.glyphText("running", "status.running", []ui.ToneSpan{{From: 2, To: 5, Tone: "match"}})
	if text != "界 running" || shifted[0].From != 4 || shifted[0].To != 7 {
		t.Fatalf("prefix offsets %q %+v", text, shifted)
	}
	text, _ = c.glyphText("unchanged", "accent", nil)
	if text != "unchanged" {
		t.Fatal(text)
	}
	if got := statusLabel("★", "status.starred", c.glyphs, true); got != "S" {
		t.Fatalf("duplicated symbol %q", got)
	}
	if got := statusLabel("S starred", "status.starred", c.glyphs, true); got != "S starred" {
		t.Fatalf("duplicated prefix %q", got)
	}
	text, shifted = c.glyphText("", "", []ui.ToneSpan{{From: 0, To: 0, Tone: "status.starred"}})
	if text != "S" || shifted[0].From != 0 {
		t.Fatalf("empty glyph slot %q %+v", text, shifted)
	}
}
