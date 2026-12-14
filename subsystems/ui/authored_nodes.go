package ui

import (
	"fmt"
	"maps"
	"strconv"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// buildAuthoredNode expands adapter and template leaves embedded in an
// otherwise native authored ViewNode document.
func (r *ViewRegistry) buildAuthoredNode(node ui.ViewNode, in values.ViewInput, prep *viewPreparation, path string) (ui.ViewNode, error) {
	leaf, key, ref, err := authoredLeaf(node, in, path)
	if err != nil {
		return ui.ViewNode{}, err
	}
	if key != "" || ref != "" {
		in = leaf
		if ref == "" {
			return r.build(key, in, prep)
		}
		rec, err := inputRecord(in)
		if err != nil {
			return ui.ViewNode{}, err
		}
		c, err := r.authoredComposition(rec.Reader(), ref)
		if err != nil {
			return ui.ViewNode{}, err
		}
		buildLeaf := func(key string, leaf values.ViewInput, _ bool) (ui.ViewNode, error) {
			if key == "stored_page" {
				return ui.ViewNode{}, fmt.Errorf("stored page cannot embed itself")
			}
			return r.build(key, leaf, prep)
		}
		return c.render(c.root, path, in, buildLeaf, false)
	}
	for i, child := range node.Children {
		resolved, err := r.buildAuthoredNode(child, in, prep, path+"/"+strconv.Itoa(i))
		if err != nil {
			return ui.ViewNode{}, err
		}
		node.Children[i] = resolved
	}
	return node, nil
}

func authoredLeaf(node ui.ViewNode, in values.ViewInput, path string) (values.ViewInput, string, string, error) {
	params := values.Args(node.Props)
	var key, ref string
	switch node.Kind {
	case "view":
		key = params.String("viewKey", "")
		if key == "" || key == "stored_page" || key == "composition" {
			return in, "", "", fmt.Errorf("invalid authored viewKey %q", key)
		}
	case "template":
		ref = params.String("templateRef", "")
		if ref == "" {
			return in, "", "", fmt.Errorf("authored template needs templateRef")
		}
	default:
		return in, "", "", nil
	}
	in.Params = maps.Clone(in.Params)
	if in.Params == nil {
		in.Params = values.Map{}
	}
	for property, value := range node.Props {
		if property != "viewKey" && property != "templateRef" {
			in.Params[property] = value
		}
	}
	in.Params["id"] = path
	return in, key, ref, nil
}

func (r *ViewRegistry) authoredComposition(reader values.GraphReader, ref string) (*composition, error) {
	if reader == nil {
		return nil, fmt.Errorf("cannot load template %q without a record reader", ref)
	}
	cacheKey := compositionLookupKey(r.Revision(), reader.Rev(), "", ref, nil)
	return r.getOrCompileComposition(cacheKey, func() (*composition, error) {
		c := &composition{views: r, templates: make(map[string]*part), templateRef: ref}
		if err := c.load(reader, ref); err != nil {
			return nil, err
		}
		c.root = c.templates[ref]
		c.finalizeCompilation(cacheKey)
		return c, nil
	})
}
