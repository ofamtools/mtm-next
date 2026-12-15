package subsystems

import (
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
)

const variantContentLimit = 256 << 10

func variantSubject(rs values.RunState) values.Record {
	subject, _ := rs.Value("$subject")
	if record, ok := subject.(values.Record); ok && record.VariantCount() > 1 {
		return record
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	record, _ := region.ActiveDetailRecord()
	return record
}

func noVariants(rs values.RunState) values.RunState {
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "No duplicate variants on this item", Tone: "info"}))
}

func (p *Prototype) stepCompareVariants(rs values.RunState, args values.Args) values.RunState {
	record := variantSubject(rs)
	members := record.Variants()
	switch len(members) {
	case 0, 1:
		return noVariants(rs)
	case 2:
		return p.compareVariants(rs, args, record, members, 0, 1)
	default:
		return p.pickVariant(rs, args, "Choose variant A", members, -1, func(state values.RunState, a int) values.RunState {
			return p.pickVariant(state, args, "Choose variant B", members, a, func(state values.RunState, b int) values.RunState {
				return p.compareVariants(state, args, record, members, a, b)
			})
		})
	}
}

func (p *Prototype) stepInspectVariant(rs values.RunState, args values.Args) values.RunState {
	record := variantSubject(rs)
	members := record.Variants()
	if len(members) < 2 {
		return noVariants(rs)
	}
	return p.pickVariant(rs, args, "Inspect variant", members, -1, func(state values.RunState, index int) values.RunState {
		member := p.variantContent(members[index])
		selected := record.VariantRecord(member, index)
		page, err := p.UI().Open(values.Route{View: args.String("view", "record_variant"), Params: values.Map{
			"title": selected.HumanTitle(), "items": []values.Record{selected},
		}})
		if err != nil {
			return state.Fail(err)
		}
		return state.WithScreen(state.Screen().Push(page))
	})
}

func (p *Prototype) pickVariant(rs values.RunState, args values.Args, title string, members []values.Map, exclude int, choose func(values.RunState, int) values.RunState) values.RunState {
	items := make([]values.Map, 0, len(members))
	labels := values.VariantLabels(members)
	for i, member := range members {
		if i != exclude {
			items = append(items, values.Map{
				"id": fmt.Sprint(i + 1), "index": i, "title": fmt.Sprintf("#%d  %s", i+1, labels[i]),
				"description": values.VariantLocator(member),
			})
		}
	}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{"title": title, "items": items},
		func(state values.RunState, picked values.Record) values.RunState {
			return choose(state.WithScreen(state.Screen().Pop()), values.Args(picked.Raw()).Int("index", 0))
		})
}

func (p *Prototype) compareVariants(rs values.RunState, args values.Args, record values.Record, members []values.Map, a, b int) values.RunState {
	left, right := p.variantContent(members[a]), p.variantContent(members[b])
	labels := values.VariantLabels(members)
	labelA, labelB := labels[a], labels[b]
	title := fmt.Sprintf("Compare variants: %s (#%d %s vs #%d %s)", record.HumanTitle(), a+1, labelA, b+1, labelB)
	return p.stepCrossRefOpen(rs, values.Args{
		"a": record.VariantRecord(left, a), "b": record.VariantRecord(right, b),
		"view": args.String("view", "crossref"), "title": title,
		"contentDiff": variantContentDiff(left, right),
	})
}

func (p *Prototype) variantContent(member values.Map) values.Map {
	copy := maps.Clone(member)
	args := values.Args(copy)
	if args.String("topic", "") != "" && args.String("section", "") != "" {
		if title, content, err := p.readManual(args, variantContentLimit); err == nil {
			copy["title"], copy["content"] = title, content
		}
		return copy
	}
	if content, ok := p.readVariantText(args.String("path", "")); ok {
		copy["content"] = content
	}
	return copy
}

func (p *Prototype) readVariantText(path string) (string, bool) {
	var file io.ReadCloser
	var err error
	if strings.HasPrefix(path, "embedded:") {
		file, err = p.aiTools.OpenEmbeddedDefinition(path)
	} else {
		info, statErr := os.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() {
			return "", false
		}
		file, err = os.Open(path)
	}
	if err != nil {
		return "", false
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, variantContentLimit+1))
	if err != nil || len(raw) > variantContentLimit || !utf8.Valid(raw) || strings.IndexByte(string(raw), 0) >= 0 {
		return "", false
	}
	return string(raw), true
}

func variantContentDiff(a, b values.Map) values.Map {
	left, okA := a["content"].(string)
	right, okB := b["content"].(string)
	if !okA || !okB {
		hash := values.Args(a).String("contentHash", "")
		if hash != "" && hash == values.Args(b).String("contentHash", "") {
			return values.Map{"Status": values.CrossRefSame.String(), "Dimension": "Content", "Name": "contentDiff", "Details": "Identical content hashes"}
		}
		return nil
	}
	row := values.Map{"Status": values.CrossRefSame.String(), "Dimension": "Content", "Name": "contentDiff", "A": "Identical", "B": "Identical", "Details": "Content is identical"}
	if left != right {
		details := comparisonBlock(formatUnifiedDiff(values.VariantLabel(a), values.VariantLabel(b), left, right))
		row["Status"], row["A"], row["B"], row["Details"] = values.CrossRefDifferent.String(), "Variant A", "Variant B", details
	}
	return row
}
