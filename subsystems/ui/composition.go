package ui

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Assembly loads template definitions once. Each projection supplies the
// current scoped inputs to the same view registry, including for outline labels.
type composition struct {
	views     *ViewRegistry
	buildLeaf func(string, values.ViewInput) (ochazukeui.ViewNode, error)
	root      *part
	templates map[string]*part
	variants  []variation
}

type variation struct {
	ForKind, When, TemplateRef string
	guard                      expr.Expr
}

type part struct {
	Stack, Split                    []*part
	Repeat, When, TemplateRef, Tone string
	Leaf                            any
	Body, Else                      *part
	guard                           expr.Expr
}

func definition(reader values.GraphReader, kind, id string, target any) error {
	ref := values.Ref{Kind: kind, ID: strings.TrimPrefix(id, kind+":")}
	rec, err := reader.Load(ref)
	if err != nil {
		return fmt.Errorf("%s: %w", ref, err)
	}
	if err := decodeRecordJSON(rec.Raw(), target); err != nil {
		return fmt.Errorf("%s: %w", ref, err)
	}
	return nil
}

func (a *PageAssembler) composeRegion(rc *values.RegionConfig) error {
	if rc.ScopeRef != "" {
		var scope struct{ Source *values.SourceConfig }
		if err := definition(a.reader, "view.scope", rc.ScopeRef, &scope); err != nil {
			return err
		}
		if scope.Source == nil {
			return fmt.Errorf("scope %q needs a source", rc.ScopeRef)
		}
		rc.Source = *scope.Source
	}
	var refs []string
	if rc.Outline != nil {
		refs = rc.Outline.TemplateRefs()
	}
	if len(refs) == 0 && rc.ViewRef == "" && rc.TemplateRef == "" {
		return nil
	}
	c := &composition{templates: make(map[string]*part)}
	if a.loader != nil {
		c.views = a.loader.views
	}
	if rc.ViewRef != "" {
		var view struct {
			TemplateRef string
			Variants    []variation
		}
		if err := definition(a.reader, "view", rc.ViewRef, &view); err != nil {
			return err
		}
		c.variants = view.Variants
		for i, v := range c.variants {
			guard, err := expr.Parse(v.When)
			if err != nil {
				return err
			}
			c.variants[i].guard = guard
			refs = append(refs, v.TemplateRef)
		}
		if rc.TemplateRef == "" {
			rc.TemplateRef = view.TemplateRef
		}
		if rc.TemplateRef == "" {
			return fmt.Errorf("view %q needs a templateRef", rc.ViewRef)
		}
	}
	if rc.TemplateRef != "" {
		rc.ViewKey = "composition"
		refs = append(refs, rc.TemplateRef)
	}
	for _, ref := range refs {
		if err := c.load(a.reader, ref); err != nil {
			return err
		}
	}
	c.root = c.templates[rc.TemplateRef]
	rc.ViewParams = maps.Clone(rc.ViewParams)
	if rc.ViewParams == nil {
		rc.ViewParams = values.Map{}
	}
	if rc.TemplateRef != "" && a.viewKey(*rc) == "composition" {
		if key, params := c.rootAdapter(); key != "" {
			rc.ViewKey = key
			rc.ViewKeyFrom, rc.ViewKeySetting = "", ""
			maps.Copy(rc.ViewParams, params)
			rc.ViewParamSettings = maps.Clone(rc.ViewParamSettings)
			for name := range params {
				delete(rc.ViewParamSettings, name)
			}
		}
	}
	rc.ViewParams["composition"] = c
	return nil
}

// rootAdapter identifies a region whose template contributes exactly one
// adapter and no layout or record selection of its own.
func (c *composition) rootAdapter() (string, values.Map) {
	if len(c.variants) != 0 {
		return "", nil
	}
	for p := c.root; p != nil; p = c.templates[p.TemplateRef] {
		if p.When != "" || p.Repeat != "" || p.Stack != nil || p.Split != nil {
			return "", nil
		}
		if p.TemplateRef == "" {
			leaf, _ := p.Leaf.(values.Map)
			params, _ := leaf["viewParams"].(values.Map)
			return values.Args(leaf).String("viewKey", ""), params
		}
	}
	return "", nil
}

func (c *composition) load(reader values.GraphReader, ref string) error {
	if prev, seen := c.templates[ref]; seen {
		if prev == nil {
			return fmt.Errorf("cyclic template reference %q", ref)
		}
		return nil
	}
	c.templates[ref] = nil
	var t struct{ Root *part }
	if err := definition(reader, "template", ref, &t); err != nil {
		return err
	}
	if err := c.resolve(reader, t.Root); err != nil {
		return fmt.Errorf("template %q: %w", ref, err)
	}
	c.templates[ref] = t.Root
	return nil
}

func (c *composition) resolve(reader values.GraphReader, p *part) error {
	if p == nil {
		return fmt.Errorf("missing template node")
	}
	if p.TemplateRef != "" && p.Body == nil && (p.When != "" || p.Repeat != "") {
		p.Body = &part{TemplateRef: p.TemplateRef}
		p.TemplateRef = ""
	}
	switch {
	case p.TemplateRef != "":
		return c.load(reader, p.TemplateRef)
	case p.When != "" || p.Repeat != "":
		guard, err := expr.Parse(p.When)
		if err != nil {
			return err
		}
		p.guard = guard
		if p.Else != nil {
			if err := c.resolve(reader, p.Else); err != nil {
				return err
			}
		}
		return c.resolve(reader, p.Body)
	case p.Stack != nil || p.Split != nil:
		for _, kids := range [][]*part{p.Stack, p.Split} {
			for _, child := range kids {
				if err := c.resolve(reader, child); err != nil {
					return err
				}
			}
		}
	case p.Leaf == nil:
		return fmt.Errorf("expected stack, split, repeat, when, leaf or templateRef")
	default:
		if _, ok := p.Leaf.(string); ok {
			return nil
		}
		spec, _ := p.Leaf.(values.Map)
		key := values.Args(spec).String("viewKey", "")
		if key == "composition" {
			return fmt.Errorf("recursive composition leaf: reference a nested template with templateRef")
		}
		if c.views == nil {
			return fmt.Errorf("no view registry for leaf %q", key)
		}
		if _, ok := c.views.Lookup(key); !ok {
			return fmt.Errorf("unknown leaf viewKey %q", key)
		}
	}
	return nil
}

func buildComposition(in values.ViewInput) (ochazukeui.ViewNode, error) {
	c, ok := in.Params["composition"].(*composition)
	if !ok || c.root == nil {
		return ochazukeui.ViewNode{}, fmt.Errorf("composition needs a viewRef or templateRef")
	}
	root := c.root
	rec, _ := inputRecord(in)
	for _, v := range c.variants {
		if (v.ForKind == "" || v.ForKind == rec.Kind()) && v.guard.Eval(rec.Raw()) {
			root = c.templates[v.TemplateRef]
			break
		}
	}
	id := nodeID(in, "composition")
	n, err := c.render(root, id, in)
	if n.Kind == "" {
		n = withRecordTheme(textNode(id, "", ""), in)
	}
	return n, err
}

func (c *composition) render(p *part, id string, in values.ViewInput) (ochazukeui.ViewNode, error) {
	if p == nil {
		return ochazukeui.ViewNode{}, nil
	}
	if p.TemplateRef != "" {
		return c.render(c.templates[p.TemplateRef], id, in)
	}
	rec, _ := inputRecord(in)
	if p.When != "" {
		if !p.guard.Eval(rec.Raw()) {
			return c.render(p.Else, id, in)
		}
		if p.Repeat == "" {
			return c.render(p.Body, id, in)
		}
	}
	switch leaf := p.Leaf.(type) {
	case string:
		n := textNode(id, interpolate(leaf, rec), p.Tone)
		if !rec.Ref().IsZero() {
			n.Scope = rec.Kind()
			n.Ref = coreRef(rec.Ref())
		}
		return withRecordTheme(n, in), nil
	case values.Map:
		in.Params = maps.Clone(in.Params)
		key := values.Args(leaf).String("viewKey", "")
		params, _ := leaf["viewParams"].(values.Map)
		maps.Copy(in.Params, params)
		delete(in.Params, "composition")
		in.Params["id"] = id
		buildLeaf := c.buildLeaf
		if buildLeaf == nil {
			buildLeaf = c.views.Build
		}
		return buildLeaf(key, in)
	}
	n := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Gap: 1}
	add := func(key string, child *part, scope values.ViewInput) error {
		node, err := c.render(child, id+"/"+key, scope)
		if node.Kind != "" {
			n.Children = append(n.Children, node)
		}
		return err
	}
	if p.Repeat != "" {
		seen := make(map[values.Ref]int)
		for i, row := range repeatRows(in, rec, p.Repeat) {
			key := strconv.Itoa(i)
			if ref := row.Ref(); !ref.IsZero() {
				key = url.PathEscape(ref.String()) + "@" + strconv.Itoa(seen[ref])
				seen[ref]++
			}
			if err := add(key, p.Body, templateRecordInput(in, row)); err != nil {
				return n, err
			}
		}
	} else {
		kids := p.Stack
		if p.Split != nil {
			n.Kind = ochazukeui.KindHStack
			kids = p.Split
		}
		for i, child := range kids {
			if err := add(strconv.Itoa(i), child, in); err != nil {
				return n, err
			}
		}
	}
	return withRecordTheme(n, in), nil
}

func templateRecordInput(in values.ViewInput, rec values.Record) values.ViewInput {
	params := maps.Clone(in.Params)
	delete(params, "active")
	params["focused"] = false
	if _, ok := params["trail"]; ok {
		params["trail"] = []string{rec.HumanTitle()}
	}
	return values.ViewInput{Record: &rec, Params: params, Decorators: in.Decorators}
}

func repeatRows(in values.ViewInput, rec values.Record, key string) []values.Record {
	if key == "items" {
		return inputSet(in).Items()
	}
	var rows []values.Record
	value := rec.Field(key).Value
	items, _ := value.([]any)
	if list, ok := value.([]string); ok {
		for _, s := range list {
			items = append(items, s)
		}
	}
	for _, item := range items {
		props, ok := item.(values.Map)
		if !ok {
			props = values.Map{"value": item}
		}
		ref := values.Ref{Kind: values.Args(props).String("kind", ""), ID: values.Args(props).String("id", "")}
		rows = append(rows, values.NewRecord(ref, values.Schema{}, props, nil, nil))
	}
	return rows
}

var tokens = regexp.MustCompile(`\{\{[^{}]+\}\}`)

func interpolate(text string, rec values.Record) string {
	return tokens.ReplaceAllStringFunc(text, func(s string) string {
		key := strings.TrimSpace(s[2 : len(s)-2])
		switch key {
		case "title":
			return rec.Title()
		case "id":
			return rec.Ref().ID
		case "kind":
			return rec.Kind()
		case "ref":
			return rec.Ref().String()
		}
		return rec.Field(key).DisplayText()
	})
}

// A tree label is a single line of the same composed content.
func templateLabel(in values.ViewInput, rec values.Record, ref string) string {
	c, _ := in.Params["composition"].(*composition)
	if c == nil || c.templates[ref] == nil {
		return rec.Title()
	}
	root, err := c.render(c.templates[ref], "label", templateRecordInput(in, rec))
	if err != nil {
		return err.Error()
	}
	var parts []string
	var collect func(ochazukeui.ViewNode)
	collect = func(n ochazukeui.ViewNode) {
		if s, ok := n.Props["text"].(string); ok {
			parts = append(parts, s)
		}
		for _, ch := range n.Children {
			collect(ch)
		}
	}
	collect(root)
	return strings.Join(parts, " ")
}
