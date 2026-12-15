package subsystems

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepCrossRefPick(rs values.RunState, args values.Args) values.RunState {
	screen := rs.Screen()
	_, origin := screen.Top().Page().FocusedLeaf()
	left, ok := origin.Selected()
	items := origin.Nav().Items()
	if subject, has := rs.Value("$subject"); has {
		if rec, isRec := subject.(values.Record); isRec && !rec.Ref().IsZero() && (args.Bool("schemas", false) || !ok) {
			left, ok = rec, true
		}
	}
	if !ok {
		return rs.Fail(fmt.Errorf("select a row to compare"))
	}
	if args.Bool("schemas", false) && (items.Empty() || (left.Kind() == "noun" && items.Items()[0].Kind() != "noun")) {
		if nouns, err := p.Config().Query(values.QuerySpec{Kind: "noun"}); err == nil && !nouns.Empty() {
			items = nouns
		}
	}
	choose := func(state values.RunState, right values.Record) values.RunState {
		return state.Invoke(values.Command{
			Verb: args.String("onPick", ""),
			Args: values.Args{
				"a": left, "b": right, "view": args["view"],
				"schemas": args["schemas"], "replacePicker": true,
			},
		})
	}
	title := "Compare " + left.HumanTitle() + " with"
	kinds := p.kindsFrom(left.Kind())
	if view := p.recordPickerPage(args, "explorer.crossref.pickerLayout"); view != "" {
		return p.openRecordPicker(rs, view, values.Map{"title": title, "items": items, "kinds": kinds}, choose)
	}
	return rs.OpenNested(p.UI(), values.NounRecordLevels(p.reader, title, kinds, args.Bool("includeArchived", false),
		values.NestedLevel{Choose: choose}))
}

// recordPickerPage names the page a cross-noun record picker opens: the picker
// argument, or crossref_picker for the split layout. Empty means nested.
func (p *Prototype) recordPickerPage(args values.Args, layoutSetting string) string {
	if view := args.String("picker", ""); view != "" {
		return view
	}
	if p.settings.String(layoutSetting, "nested") == "split" {
		return "crossref_picker"
	}
	return ""
}

func (p *Prototype) openRecordPicker(rs values.RunState, view string, params values.Map, choose func(values.RunState, values.Record) values.RunState) values.RunState {
	page, err := p.UI().Open(values.Route{View: view, Params: params})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
		return region.WithSelection(choose)
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

// kindsFrom lists every noun with first at the top.
func (p *Prototype) kindsFrom(first string) []string {
	others := slices.DeleteFunc(append(p.explorerKinds(), "noun"), func(kind string) bool { return kind == first })
	slices.Sort(others)
	return append([]string{first}, slices.Compact(others)...)
}

func (p *Prototype) stepCrossRefOpen(rs values.RunState, args values.Args) values.RunState {
	a, err := p.readStepRecord(args, "a")
	if err != nil {
		return rs.Fail(err)
	}
	b, err := p.readStepRecord(args, "b")
	if err != nil {
		return rs.Fail(err)
	}
	diff, err := p.compare(a, b, args.Bool("schemas", false))
	if err != nil {
		return rs.Fail(err)
	}
	rows := comparisonRows(diff)
	if content, ok := args["contentDiff"].(values.Map); ok && content != nil {
		rows = append([]values.Map{content}, rows...)
	}
	page, err := p.UI().Open(values.Route{View: args.String("view", ""), Params: values.Map{
		"title":   args.String("title", fmt.Sprintf("Compare A %s with B %s", a.Ref(), b.Ref())),
		"summary": comparisonSummary(diff), "items": rows,
	}})
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	if args.Bool("replacePicker", false) {
		screen = screen.Pop()
	}
	return rs.WithScreen(screen.Push(page))
}

func (p *Prototype) compare(a, b values.Record, schemas bool) (values.CrossRefDiff, error) {
	catalog := p.Catalog().Open()
	if schemas {
		return values.CompareNouns(p.nounSnapshot(a.NamedKind(), catalog), p.nounSnapshot(b.NamedKind(), catalog))
	}
	snapshot := func(rec values.Record) (values.RecordSnapshot, error) {
		edges, err := rec.Relations()
		return values.RecordSnapshot{
			Record: rec, Relations: edges, Profile: catalog.Noun(rec.Kind()),
			Common: catalog.Noun("record"), Wildcard: catalog.Noun("*"),
		}, err
	}
	left, err := snapshot(a)
	if err != nil {
		return values.CrossRefDiff{}, err
	}
	right, err := snapshot(b)
	if err != nil {
		return values.CrossRefDiff{}, err
	}
	return values.CompareRecords(left, right)
}

// explorerKinds combines runtime, storage and configured noun definitions.
func (p *Prototype) explorerKinds() []string {
	kinds := make(map[string]struct{})
	for _, kind := range p.Registry().Kinds() {
		kinds[kind] = struct{}{}
	}
	for _, kind := range p.Records().SchemaKinds() {
		kinds[kind] = struct{}{}
	}
	nouns, _ := p.Config().Query(values.QuerySpec{Kind: "noun"})
	for _, noun := range nouns.Items() {
		kinds[noun.NamedKind()] = struct{}{}
	}
	return slices.Sorted(maps.Keys(kinds))
}

func (p *Prototype) nounSnapshot(kind string, catalog values.Catalog) values.NounSnapshot {
	schema, _ := p.reader.Schema(kind)
	decl, _ := p.Config().Load(values.Ref{Kind: "noun", ID: kind})
	return values.NounSnapshot{Schema: schema, Declaration: decl.Raw(), Profile: catalog.Noun(kind)}
}

func comparisonSummary(diff values.CrossRefDiff) string {
	return fmt.Sprintf("DIFF %s  ·  A-only %s  ·  B-only %s  ·  SAME %s",
		values.FormatCount(diff.Count(values.CrossRefDifferent)), values.FormatCount(diff.Count(values.CrossRefAOnly)),
		values.FormatCount(diff.Count(values.CrossRefBOnly)), values.FormatCount(diff.Count(values.CrossRefSame)))
}

func comparisonRows(diff values.CrossRefDiff) []values.Map {
	rows := diff.Rows()
	out := make([]values.Map, 0, len(rows))
	for _, row := range rows {
		a, b := comparisonCell(row.A), comparisonCell(row.B)
		out = append(out, values.Map{
			"Status": row.Status.String(), "Dimension": row.Dimension, "Name": row.Name, "A": a, "B": b,
			"Details": "#### A\n\n" + comparisonBlock(row.A) + "\n\n#### B\n\n" + comparisonBlock(row.B),
		})
	}
	return out
}

func comparisonCell(text string) string {
	if text == "" {
		return "—"
	}
	return text
}

func comparisonBlock(text string) string {
	var formatted bytes.Buffer
	if json.Indent(&formatted, []byte(text), "", "  ") == nil {
		text = formatted.String()
	}
	return "    " + strings.ReplaceAll(comparisonCell(text), "\n", "\n    ")
}
