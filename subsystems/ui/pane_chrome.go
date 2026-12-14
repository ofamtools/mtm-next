package ui

import (
	"path/filepath"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildRecordHeader presents a route record and its prepared related rows
// using the fields chosen in the view parameters.
func buildRecordHeader(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "record-header")
	params := values.Args(in.Params)
	var identity, badges []ochazukeui.InlineRun
	if in.Record != nil && !in.Record.Ref().IsZero() {
		record := *in.Record
		identity = append(identity, ochazukeui.InlineRun{Text: record.Title(), Tone: "accent"})
		if path := record.Field(params.String("headerPathField", "")).DisplayText(); path != "" {
			identity = append(identity, ochazukeui.InlineRun{Text: "  " + homeRelativePath(path, params.String("homeDir", "")), Tone: "muted"})
		}
		if field := params.String("headerRelatedStatusField", ""); field != "" && in.Set != nil && !in.Set.Empty() {
			identity = append(identity, ochazukeui.InlineRun{Text: "  |  ", Tone: "muted"})
			identity = append(identity, headerStatusDots(*in.Set, field, params.String("headerRelatedTonePrefix", ""), decodeStringMap(params["statusGlyphs"]))...)
		}
		badges = headerBadges(record, in.Terminal, params)
	}
	line := func(suffix string, runs []ochazukeui.InlineRun) ochazukeui.ViewNode {
		return ochazukeui.ViewNode{
			ID: id + suffix, Kind: ochazukeui.KindText, Box: layout.Constraints{FixedH: 1},
			Props: map[string]any{"runs": runs},
		}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: 2},
		Children: []ochazukeui.ViewNode{line("/identity", identity), line("/badges", badges)},
	}, nil
}

func homeRelativePath(path, home string) string {
	if home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, strings.TrimRight(home, string(filepath.Separator))+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

func headerStatusDots(rows values.RecordSet, field, tonePrefix string, glyphs map[string]string) []ochazukeui.InlineRun {
	dots := make([]ochazukeui.InlineRun, 0, rows.Len())
	for _, record := range rows.Items() {
		status := record.Field(field).DisplayText()
		glyph := glyphs[status]
		if displayWidth(glyph) != 1 || strings.ContainsFunc(glyph, unicode.IsControl) {
			glyph = "•"
		}
		tone := "muted"
		if tonePrefix != "" {
			tone = tonePrefix + status
		}
		dots = append(dots, ochazukeui.InlineRun{Text: "[" + glyph + "]", Tone: tone})
	}
	return dots
}

func headerBadges(record values.Record, terminal *values.TerminalBuffer, params values.Args) []ochazukeui.InlineRun {
	fallbacks := decodeStringMap(params["headerBadgeFallbacks"])
	prefixes := decodeStringMap(params["headerBadgePrefixes"])
	var badges []ochazukeui.InlineRun
	add := func(label, tone string) {
		if len(badges) > 0 {
			badges = append(badges, ochazukeui.InlineRun{Text: " | ", Tone: "muted"})
		}
		badges = append(badges, ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone})
	}
	for _, field := range params.Strings("headerBadgeFields") {
		value := record.Field(field).DisplayText()
		if fallback := fallbacks[strings.ToLower(field)]; value == "" && fallback != "" {
			value = record.Field(fallback).DisplayText()
		}
		if value != "" {
			if prefix := prefixes[strings.ToLower(field)]; prefix != "" {
				value = prefix + " " + value
			}
			add(value, "muted")
		}
	}
	if field := params.String("headerStatusField", ""); field != "" {
		status := record.Field(field).DisplayText()
		if terminal != nil && terminal.HookState() != "" {
			status = terminal.HookState()
		}
		if status != "" {
			add(status, "status."+status)
		}
	}
	return badges
}
