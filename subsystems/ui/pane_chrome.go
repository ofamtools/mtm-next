package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildRecordHeader presents a route record and its prepared related rows
// using the fields chosen in the view parameters.
func buildRecordHeader(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "record-header")
	params := values.Args(in.Params)
	treeRows := params.Bool("headerRelatedTree", false)
	liveOnly := params.Bool("headerRelatedLiveOnly", false)
	maxLines := params.Int("headerRelatedMaxLines", 3)
	field := params.String("headerRelatedStatusField", "")
	tonePrefix := params.String("headerRelatedTonePrefix", "")
	var trees []values.RecordTree
	var identity, badges []ochazukeui.InlineRun
	if in.Record != nil && !in.Record.Ref().IsZero() {
		record := *in.Record
		identity = append(identity, ochazukeui.InlineRun{Text: record.Title(), Tone: "accent"})
		if path := record.Field(params.String("headerPathField", "")).DisplayText(); path != "" {
			identity = append(identity, ochazukeui.InlineRun{Text: "  " + homeRelativePath(path, params.String("homeDir", "")), Tone: "muted"})
		}
		if field != "" && in.Set != nil && !in.Set.Empty() {
			related := in.Set.Items()
			if treeRows || liveOnly {
				trees = headerRelatedTrees(related, params, field, liveOnly)
				related = values.FlattenRecordTrees(trees)
			}
			if !treeRows && len(related) > 0 {
				identity = append(identity, ochazukeui.InlineRun{Text: "  |  ", Tone: "muted"})
				swatches, _, _ := swatchStripRuns(related, in, field, tonePrefix)
				identity = append(identity, swatches...)
			}
		}
		badges = headerBadges(record, in.Terminal, params)
	}
	line := func(suffix string, runs []ochazukeui.InlineRun) ochazukeui.ViewNode {
		return ochazukeui.ViewNode{
			ID: id + suffix, Kind: ochazukeui.KindText, Box: layout.Constraints{FixedH: 1},
			Props: map[string]any{"runs": runs},
		}
	}
	children := []ochazukeui.ViewNode{line("/identity", identity), line("/badges", badges)}
	shown, hidden, titleColW := 0, 0, 0
	if treeRows {
		shown = len(trees)
		if maxLines > 0 {
			shown = min(shown, maxLines)
		}
		hidden = len(trees) - shown
		alignColumns := params.Bool("headerRelatedAlignColumns", true)
		maxTitleW := params.Int("headerRelatedTitleMaxWidth", 48)
		var titles []string
		if alignColumns && shown > 0 {
			titles = make([]string, shown)
			for i, tree := range trees[:shown] {
				title := tree.Root.Title()
				if maxTitleW > 0 {
					title = truncDisplay(title, maxTitleW)
				} else {
					title = strings.Join(strings.Fields(title), " ")
				}
				titles[i] = title
				titleColW = max(titleColW, displayWidth(title))
			}
		}
		for i, tree := range trees[:shown] {
			runs, _, _ := swatchStripRuns([]values.Record{tree.Root}, in, field, tonePrefix)
			var title string
			if alignColumns {
				title = titles[i] + strings.Repeat(" ", titleColW-displayWidth(titles[i]))
			} else {
				title = strings.TrimSpace(tree.Root.Title())
			}
			runs = append(runs, ochazukeui.InlineRun{Text: " " + title, Tone: "muted"})
			if len(tree.Children) > 0 {
				runs = append(runs, ochazukeui.InlineRun{Text: "  "})
				swatches, _, _ := swatchStripRuns(tree.Children, in, field, tonePrefix)
				runs = append(runs, swatches...)
			}
			if i == shown-1 && hidden > 0 {
				format := params.String("headerRelatedOverflowFormat", "+%d more")
				runs = append(runs, ochazukeui.InlineRun{Text: "  " + fmt.Sprintf(format, hidden), Tone: "muted"})
			}
			children = append(children, line("/lanes/"+strconv.Itoa(i), runs))
		}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: len(children)},
		Children: children,
		Facts: map[string]any{
			"laneLinesShown": shown, "laneTreesHidden": hidden, "laneTreesTotal": len(trees),
			"laneTitleColumnWidth": titleColW,
			"liveOnly":             liveOnly, "maxLaneLines": maxLines,
		},
	}, nil
}

func headerRelatedTrees(records []values.Record, params values.Args, field string, liveOnly bool) []values.RecordTree {
	spec := values.TreeLivenessSpec{
		ParentFields:    params.Strings("headerRelatedParentFields"),
		StatusField:     field,
		ActiveStatuses:  params.Strings("headerRelatedActiveStatuses"),
		RecentStatuses:  params.Strings("headerRelatedRecentStatuses"),
		RecentWindow:    params.String("headerRelatedRecentWindow", "30m"),
		TimestampFields: params.Strings("headerRelatedTimestampFields"),
	}
	cfg := spec.Config(nil)
	cfg.Enabled = liveOnly
	now, ok := params["now"].(time.Time)
	if !ok {
		now = time.Now()
	}
	return values.FilterLiveTrees(records, cfg, now)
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
