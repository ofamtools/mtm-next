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
	focused, _ := in.Params["focused"].(bool)
	showZeroBadges := values.Args(in.Params).Bool("showZeroBadges", false)
	for i, rec := range set.Items() {
		cid := fmt.Sprintf("%s/%d", id, offset+i)
		if heading, exists := headings[i]; exists {
			cards = append(cards, textNode(cid+"/group", heading, "accent"))
		}
		badges := r.decorators.Decorate(in.Decorators, rec)
		if in.Nav != nil {
			for _, count := range in.Nav.RelationCounts(rec.Ref()) {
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
		var body []ochazukeui.ViewNode
		if active {
			focusTarget = cid
			body = cardFields(cid, rec, fields)
			if focused {
				badges = append(badges, ochazukeui.Badge{Text: "▸", Tone: "focus"})
			}
		}
		cards = append(cards, ochazukeui.ViewNode{
			ID: cid, Kind: ochazukeui.KindCard, Title: rec.Title(), Ref: coreRef(rec.Ref()),
			Focusable: true, Badges: badges,
			Facts:    map[string]any{"active": active},
			Props:    map[string]any{"collapsed": len(body) == 0, "seam": "collapsed"},
			Children: body,
		})
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Traits: []string{"scroll"},
		Gap:   max(0, values.Args(in.Params).Int("cardGap", 0)),
		Props: map[string]any{"focusTarget": focusTarget}, Children: cards,
	}, nil
}

func cardFields(id string, record values.Record, names []string) []ochazukeui.ViewNode {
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
		pill := "[ " + cardFieldLabel(field) + " ]"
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
