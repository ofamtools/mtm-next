package ui

import (
	"fmt"
	"maps"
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
	params := values.Args(in.Params)
	style := params.String("style", "")
	if style == "" {
		style = params.String("cardsStyle", "")
	}
	if style == "" {
		style = params.String("cards.style", "")
	}
	fields := params.Strings("columns")
	if len(fields) == 0 && style != "" {
		fields = schemaDefaultColumns(set, in)
	}
	if in.Nav != nil && style != "" {
		fields = in.Nav.VisibleColumns(fields)
	}
	showZeroBadges := params.Bool("showZeroBadges", false)
	refCache := map[values.Ref]resolvedRefCell{}
	for i, rec := range set.Items() {
		cid := fmt.Sprintf("%s/%d", id, offset+i)
		if heading, exists := headings[i]; exists {
			cards = append(cards, textNode(cid+"/group", heading, "accent"))
		}
		badges := r.decorators.Decorate(in.Decorators, rec)
		for _, field := range params.Strings("badgeFields") {
			if text := rec.Field(field).DisplayText(); text != "" {
				badges = append(badges, ochazukeui.Badge{Text: text, Tone: params.String("badgeTone", "accent")})
			}
		}
		var relCounts []values.ChoiceOption
		if in.Nav != nil {
			relCounts = in.Nav.RelationCounts(rec.Ref())
		}
		if style != "tailored" {
			for _, count := range relCounts {
				if count.Count == 0 && !showZeroBadges {
					continue
				}
				badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("%s %d", count.Label, count.Count), Tone: count.Tone})
			}
		}
		if searchMatch(in, offset+i) {
			badges = append(badges, ochazukeui.Badge{Text: "•", Tone: "match"})
		}
		active := in.Nav != nil && i == selected
		if active {
			focusTarget = cid
		}
		if style == "compact" {
			cards = append(cards, compactCollectionCard(in, cid, rec, active, badges))
			continue
		}
		if style == "tailored" {
			var activityChildren []ochazukeui.ViewNode
			if active || params.Bool("expandAll", false) {
				activityChildren = cardActivityChildren(cid, rec, fields, in)
			}
			cards = append(cards, tailoredCollectionCard(cid, rec, active, badges, relCounts, showZeroBadges, refCache, activityChildren))
			continue
		}
		var body []ochazukeui.ViewNode
		if active || params.Bool("expandAll", false) {
			body = cardContents(cid, rec, fields, in.Params)
			body = append(body, cardActivityChildren(cid, rec, fields, in)...)
		}
		card := ochazukeui.ViewNode{
			ID: cid, Kind: ochazukeui.KindCard, Title: rec.Title(), Ref: coreRef(rec.Ref()),
			Focusable: true, Badges: badges,
			Facts:    map[string]any{"active": active},
			Props:    map[string]any{"collapsed": len(body) == 0, "seam": "collapsed"},
			Children: body,
		}
		if style == "editorial" {
			card = editorialCollectionCard(card, rec)
		}
		cards = append(cards, card)
	}
	if len(cards) == 0 {
		cards = append(cards, textNode(id+"/empty", param(in, "emptyText", "No items yet"), "muted"))
	}
	gap := max(0, params.Int("cardGap", 0))
	switch style {
	case "compact":
		gap = 0
	case "editorial", "tailored":
		gap = max(1, gap)
	}
	scroll := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Traits: []string{"scroll"},
		Gap:   gap,
		Props: map[string]any{"focusTarget": focusTarget}, Children: cards,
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

func cardFields(id string, record values.Record, names []string, brackets bool) []ochazukeui.ViewNode {
	var fields []ochazukeui.ViewNode
	for _, name := range names {
		if name == "title" {
			continue
		}
		field := record.Field(name)
		text := field.DisplayText()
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
	cardsIn := in
	cardsIn.Params = make(values.Map, len(in.Params)+2)
	maps.Copy(cardsIn.Params, in.Params)
	cardsIn.Params["id"] = id + "/cards"
	if len(values.Args(cardsIn.Params).Strings("columns")) == 0 {
		if cols := schemaDefaultColumns(inputSet(in), in); len(cols) > 0 {
			if in.Nav != nil {
				cols = in.Nav.VisibleColumns(cols)
			}
			cardsIn.Params["columns"] = cols
		}
	}
	cards, err := r.buildCards(cardsIn)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	cards.Box = layout.Constraints{Flex: 1}
	children := []ochazukeui.ViewNode{cards}
	if in.Nav != nil && len(in.Nav.Groups()) > 0 && in.Nav.GroupField() == "" {
		headings := make([]ochazukeui.TreeNode, 0, len(in.Nav.Groups()))
		for _, g := range in.Nav.Groups() {
			headings = append(headings, ochazukeui.TreeNode{
				Label: g.Label,
				Tone:  "accent",
				Badge: fmt.Sprint(g.Items.Len()),
			})
		}
		treeIn := in
		treeIn.Params = make(values.Map, len(in.Params)+1)
		maps.Copy(treeIn.Params, in.Params)
		treeIn.Params["id"] = id + "/outline"
		tree := r.treeView(treeIn, "rich", headings, len(headings))
		tree.Focusable = false
		tree.Props["headingLayout"] = "heading"
		tree.Props["active"] = -1
		tree.Props["selected"] = -1
		tree.Box = layout.Constraints{FixedH: len(headings)}
		children = []ochazukeui.ViewNode{tree, cards}
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Facts: map[string]any{"view": "rich"},
		Box:      layout.Constraints{Flex: 1},
		Props:    map[string]any{"focusTarget": cards.Props["focusTarget"]},
		Children: children,
	}, nil
}

func cardActivityChildren(cid string, rec values.Record, fields []string, in values.ViewInput) []ochazukeui.ViewNode {
	if in.Nav == nil {
		return nil
	}
	var out []ochazukeui.ViewNode
	for j, child := range in.Nav.ActivityChildren(rec.Ref()).Items() {
		childID := fmt.Sprintf("%s/child/%d", cid, j)
		var runs []ochazukeui.InlineRun
		for _, part := range in.Nav.ActivityGutter(child) {
			runs = append(runs, ochazukeui.InlineRun{Label: part.Label + " ", Tone: part.Tone})
		}
		runs = append(runs, ochazukeui.InlineRun{Label: child.Title()})
		heading := textNode(childID+"/title", child.Title(), "text")
		heading.Props["runs"] = runs
		out = append(out, ochazukeui.ViewNode{
			ID:       childID,
			Kind:     ochazukeui.KindVStack,
			Children: append([]ochazukeui.ViewNode{heading}, cardContents(childID, child, fields, in.Params)...),
		})
	}
	return out
}

func cardContents(id string, record values.Record, fields []string, params values.Map) []ochazukeui.ViewNode {
	body := cardFields(id, record, fields, values.Args(params).Bool("labelBrackets", true))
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
