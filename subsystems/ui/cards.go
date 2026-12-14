package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (r *ViewRegistry) buildCards(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "cards")
	set, selected := viewportSet(in)
	cards := make([]ochazukeui.ViewNode, 0, set.Len())
	var focusTarget string
	offset := viewportOffset(in)
	var headings map[int]string
	if in.Nav != nil && in.Nav.GroupField() != "" {
		headings = collectionHeadings(in, offset, set.Len())
	}
	args := values.Args(in.Params)
	fields := args.Strings("columns")
	opts := cardOptionsFromParams(in.Params)
	decorators := in.Decorators
	if !slices.Contains(decorators, "flag_gutter") {
		decorators = append(slices.Clone(decorators), "flag_gutter")
	}
	expandAll := args.Bool("expandAll", false)
	columnFront := args.Bool("columnFront", false)
	for i, rec := range set.Items() {
		cid := fmt.Sprintf("%s/%d", id, offset+i)
		if heading, exists := headings[i]; exists {
			cards = append(cards, textNode(cid+"/group", heading, "accent"))
		}
		badges := r.decorators.project(decorators, rec, in.Params)
		for _, field := range args.Strings("badgeFields") {
			if text := opts.time.field(rec.Field(field)); text != "" {
				tone := rec.Field(field).Tone
				if tone == "" {
					tone = args.String("badgeTone", "accent")
				}
				badges = append(badges, ochazukeui.Badge{Text: text, Tone: tone})
			}
		}
		var relCounts []values.ChoiceOption
		if in.Nav != nil {
			relCounts = in.Nav.RelationCounts(rec.Ref())
		}
		if searchMatch(in, offset+i) {
			badges = append(badges, ochazukeui.Badge{Text: "•", Tone: "match"})
		}
		active := in.Nav != nil && i == selected
		if active {
			focusTarget = cid
		}
		onBack := opts.paged && in.Nav != nil && in.Nav.CardPage(rec.Ref())%values.CardFaceCount(rec) > 0
		if !onBack {
			if custom, ok := r.renderSurfaceCard(cid, rec, offset+i, active, in, opts, badges); ok {
				cards = append(cards, highlightScopeCard(custom, in.ScopeTarget, rec))
				continue
			}
		}
		var front func() []ochazukeui.ViewNode
		// Collections can supply front content explicitly, such as an activity
		// feed's Markdown body and its nested children.
		if !args.Bool("usePresentation", false) && (expandAll || columnFront || (rec.Schema().Presentation == nil && len(fields) > 0)) {
			front = func() []ochazukeui.ViewNode {
				if !active && !expandAll {
					return nil
				}
				return cardCollectionContents(cid, rec, fields, in)
			}
		}
		card := buildPresentationCard(cid, rec, offset+i, active, in, opts, badges, relCounts, front)
		cards = append(cards, highlightScopeCard(card, in.ScopeTarget, rec))
	}
	scroll := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Traits: []string{"scroll"},
		Gap:   max(0, values.Args(in.Params).Int("cardGap", 0)),
		Props: map[string]any{"focusTarget": focusTarget}, Children: cards,
	}
	scroll = cardStyleScrollProps(scroll, opts)
	if opts.paged && in.Nav != nil {
		if rec, ok := in.Nav.Selected(); ok && in.Nav.CardPage(rec.Ref()) > 0 {
			scroll.Props["cardScrollLine"] = in.Nav.CardScrollLine(rec.Ref())
		}
	}
	if in.Nav == nil || len(in.Nav.ActivityBadges()) == 0 {
		return scroll, nil
	}
	var pills []ochazukeui.ViewNode
	for i, badge := range in.Nav.ActivityBadges() {
		tone := "muted"
		if badge.Selected() {
			tone = badge.Tone()
		}
		label := fmt.Sprintf(" %d %s %d ", i+1, badge.Label(), badge.Count())
		pills = append(pills, ochazukeui.ViewNode{ID: fmt.Sprintf("%s/type/%s", id, badge.ID()), Kind: ochazukeui.KindText, Tone: tone, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": label, "runs": []ochazukeui.InlineRun{{Kind: "badge", Label: label, Tone: tone}}}, Facts: map[string]any{"selected": badge.Selected()}})
	}
	scroll.Box = layout.Constraints{Flex: 1}
	return ochazukeui.ViewNode{ID: id + "/feed", Kind: ochazukeui.KindVStack, Children: []ochazukeui.ViewNode{{ID: id + "/types", Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: 1}, Children: pills}, scroll}}, nil
}

func cardCollectionContents(id string, rec values.Record, fields []string, in values.ViewInput) []ochazukeui.ViewNode {
	body := cardContents(id, rec, fields, in.Params)
	if in.Nav == nil {
		return body
	}
	for j, child := range in.Nav.ActivityChildren(rec.Ref()).Items() {
		childID := fmt.Sprintf("%s/child/%d", id, j)
		var runs []ochazukeui.InlineRun
		for _, part := range in.Nav.ActivityGutter(child) {
			runs = append(runs, ochazukeui.InlineRun{Label: part.Label + " ", Tone: part.Tone})
		}
		runs = append(runs, ochazukeui.InlineRun{Label: child.Title()})
		heading := textNode(childID+"/title", child.Title(), "text")
		heading.Props["runs"] = runs
		body = append(body, ochazukeui.ViewNode{ID: childID, Kind: ochazukeui.KindVStack, Children: append([]ochazukeui.ViewNode{heading}, cardContents(childID, child, fields, in.Params)...)})
	}
	return body
}

func cardFields(id string, record values.Record, names []string, brackets bool, display timestampDisplay) []ochazukeui.ViewNode {
	var fields []ochazukeui.ViewNode
	for _, name := range names {
		if name == "title" {
			continue
		}
		field := record.Field(name)
		text := display.field(field)
		if text == "" {
			continue
		}
		pill := " " + cardFieldLabel(field) + " "
		if brackets {
			pill = "[" + pill + "]"
		}
		labelNode := ochazukeui.ViewNode{
			ID:   id + "/" + name + "/label",
			Kind: ochazukeui.KindText,
			Tone: "accent",
			Box:  layout.Constraints{FixedW: len([]rune(pill))},
			Props: map[string]any{
				"text": pill,
				"runs": []ochazukeui.InlineRun{{Kind: "badge", Label: pill, Tone: "accent"}},
			},
		}
		valueNode := textNode(id+"/"+name+"/value", text, "")
		valueNode.Box = layout.Constraints{Flex: 1}
		fields = append(fields, ochazukeui.ViewNode{
			ID:       id + "/" + name,
			Kind:     ochazukeui.KindHStack,
			Gap:      1,
			Children: []ochazukeui.ViewNode{labelNode, valueNode},
		})
	}
	return fields
}

func cardFieldLabel(f values.Field) string {
	raw := fieldLabel(f)
	if f.Label != "" && f.Label != f.Name {
		return raw
	}
	var b strings.Builder
	runes := []rune(raw)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-':
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
		case i == 0 || runes[i-1] == '_' || runes[i-1] == '-':
			b.WriteRune(unicode.ToUpper(r))
		case unicode.IsUpper(r) && unicode.IsLower(runes[i-1]):
			b.WriteByte(' ')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (r *ViewRegistry) buildRich(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "rich")
	nodes, total, selected := r.groupNodes(in, inputGroups(in))
	treeIn := in
	treeIn.Params = make(values.Map, len(in.Params)+1)
	maps.Copy(treeIn.Params, in.Params)
	treeIn.Params["id"] = id + "/outline"
	tree := r.treeView(treeIn, "rich", nodes, total)
	tree.Props["selected"] = selected
	if in.Nav != nil {
		if _, ok := in.Nav.Outline(); ok && in.Nav.GroupField() == "" {
			tree, _ = r.buildTree(treeIn)
		}
	}
	tree.Props["headingLayout"] = "heading"
	cardsIn := in
	cardsIn.Params = make(values.Map, len(in.Params)+1)
	maps.Copy(cardsIn.Params, in.Params)
	cardsIn.Params["id"] = id + "/cards"
	cards, err := r.buildCards(cardsIn)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Facts: map[string]any{"view": "rich"},
		Props:    map[string]any{"focusTarget": cards.Props["focusTarget"]},
		Children: []ochazukeui.ViewNode{tree, cards},
	}, nil
}

func cardContents(id string, record values.Record, fields []string, params values.Map) []ochazukeui.ViewNode {
	body := cardFields(id, record, fields, values.Args(params).Bool("labelBrackets", true), timestampDisplayFromParams(params))
	if values.Args(params).Bool("markdownFields", false) {
		for i, field := range body {
			value := field.Children[1]
			value.Kind = ochazukeui.KindMarkdown
			value.Props = map[string]any{"markdown": value.Props["text"]}
			body[i].Children[1] = value
		}
	}
	return body
}
