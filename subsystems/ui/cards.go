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
	fields := values.Args(in.Params).Strings("columns")
	opts := cardOptionsFromParams(in.Params)
	focused := opts.focused
	showZeroBadges := opts.showZeroBadges
	usedPresentation := false
	for i, rec := range set.Items() {
		cid := fmt.Sprintf("%s/%d", id, offset+i)
		if heading, exists := headings[i]; exists {
			cards = append(cards, textNode(cid+"/group", heading, "accent"))
		}
		badges := r.decorators.Decorate(in.Decorators, rec)
		for _, field := range values.Args(in.Params).Strings("badgeFields") {
			if text := opts.time.field(rec.Field(field)); text != "" {
				tone := rec.Field(field).Tone
				if tone == "" {
					tone = values.Args(in.Params).String("badgeTone", "accent")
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
		if custom, ok := r.renderSurfaceCard(cid, rec, offset+i, active, in, opts, badges); ok {
			cards = append(cards, highlightScopeCard(custom, in.ScopeTarget, rec))
			continue
		}
		if shouldUsePresentationCard(rec, fields, in.Params) {
			usedPresentation = true
			card := buildPresentationCard(cid, rec, offset+i, active, in, opts, badges, relCounts)
			cards = append(cards, highlightScopeCard(card, in.ScopeTarget, rec))
			continue
		}
		for _, count := range relCounts {
			if count.Count == 0 && !showZeroBadges {
				continue
			}
			badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("%s %d", count.Label, count.Count), Tone: count.Tone})
		}
		var body []ochazukeui.ViewNode
		if active || values.Args(in.Params).Bool("expandAll", false) {
			body = cardContents(cid, rec, fields, in.Params)
			if in.Nav != nil {
				for j, child := range in.Nav.ActivityChildren(rec.Ref()).Items() {
					childID := fmt.Sprintf("%s/child/%d", cid, j)
					var runs []ochazukeui.InlineRun
					for _, part := range in.Nav.ActivityGutter(child) {
						runs = append(runs, ochazukeui.InlineRun{Label: part.Label + " ", Tone: part.Tone})
					}
					runs = append(runs, ochazukeui.InlineRun{Label: child.Title()})
					heading := textNode(childID+"/title", child.Title(), "text")
					heading.Props["runs"] = runs
					body = append(body, ochazukeui.ViewNode{ID: childID, Kind: ochazukeui.KindVStack, Children: append([]ochazukeui.ViewNode{heading}, cardContents(childID, child, fields, in.Params)...)})
				}
			}
			if focused && active {
				badges = append(badges, ochazukeui.Badge{Text: "▸", Tone: "focus"})
			}
		}
		spec := cardSpecFor(rec)
		accent, bg := cardAccentAndBg(rec, spec, opts.colorBy)
		card := ochazukeui.ViewNode{
			ID: cid, Kind: ochazukeui.KindCard, Title: rec.Title(), Ref: coreRef(rec.Ref()),
			Focusable: true, Badges: badges,
			Facts: map[string]any{"active": active, "nounKind": rec.Kind()},
			Props: map[string]any{
				"collapsed": len(body) == 0, "seam": "collapsed",
				"cardAccent": accent, "cardBg": bg, "cardIndex": offset + i,
			},
			Children: body,
		}
		cards = append(cards, highlightScopeCard(card, in.ScopeTarget, rec))
	}
	scroll := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Traits: []string{"scroll"},
		Gap:   max(0, values.Args(in.Params).Int("cardGap", 0)),
		Props: map[string]any{"focusTarget": focusTarget}, Children: cards,
	}
	enableStyled := usedPresentation || (hasExplicitCardStyle(in.Params) && (opts.style != "bordered" || opts.border != "rounded"))
	scroll = cardStyleScrollProps(scroll, opts, enableStyled)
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
	cardsIn.Params = make(values.Map, len(in.Params)+2)
	maps.Copy(cardsIn.Params, in.Params)
	cardsIn.Params["id"] = id + "/cards"
	cardsIn.Params["cardMode"] = "compact"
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
