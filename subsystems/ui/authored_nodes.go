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
	return r.expandAuthoredNode(node, in, path, func(key string, leaf values.ViewInput, _ bool) (ui.ViewNode, error) {
		leaf, err := prepareAuthoredSource(leaf, prep)
		if err != nil {
			return ui.ViewNode{}, err
		}
		return r.build(key, leaf, prep)
	})
}

func (r *ViewRegistry) expandAuthoredNode(node ui.ViewNode, in values.ViewInput, path string, buildLeaf leafBuilder) (ui.ViewNode, error) {
	leaf, key, ref, err := authoredLeaf(node, in, path)
	if err != nil {
		return ui.ViewNode{}, err
	}
	if key != "" {
		return buildLeaf(key, leaf, false)
	}
	if ref != "" {
		rec, err := inputRecord(in)
		if err != nil {
			return ui.ViewNode{}, err
		}
		c, err := r.authoredComposition(rec.Reader(), ref)
		if err != nil {
			return ui.ViewNode{}, err
		}
		return c.render(c.root, path, leaf, func(key string, in values.ViewInput, repeated bool) (ui.ViewNode, error) {
			if key == "stored_page" {
				return ui.ViewNode{}, fmt.Errorf("stored page cannot embed itself")
			}
			return buildLeaf(key, in, repeated)
		}, false)
	}
	for i, child := range node.Children {
		resolved, err := r.expandAuthoredNode(child, in, path+"/"+strconv.Itoa(i), buildLeaf)
		if err != nil {
			return ui.ViewNode{}, err
		}
		node.Children[i] = resolved
	}
	return node, nil
}

type authoredSource struct {
	set    values.RecordSet
	record *values.Record
	query  values.QuerySpec
	ref    values.Ref
	err    error
}

// prepareAuthoredSource resolves an authored adapter's optional record source
// before projection, using the same record/set inputs as mounted adapters.
func prepareAuthoredSource(in values.ViewInput, prep *viewPreparation) (values.ViewInput, error) {
	rawQuery, hasQuery := in.Params["query"]
	ref, hasRef := values.Args(in.Params).Ref("recordRef")
	if !hasQuery && !hasRef {
		return in, nil
	}
	subject, err := inputRecord(in)
	if err != nil || subject.Reader() == nil {
		return in, fmt.Errorf("an authored source requires a record reader")
	}
	reader := subject.Reader()
	spec := values.QuerySpec{}
	if hasQuery {
		if err := decodeRecordJSON(rawQuery, &spec); err != nil {
			return in, err
		}
	}
	resolve := func() authoredSource {
		if hasRef {
			record, err := reader.Load(ref)
			return authoredSource{ref: ref, record: &record, set: values.NewRecordSet([]values.Record{record}, reader), err: err}
		}
		set, err := reader.Query(spec)
		return authoredSource{query: spec, set: set, err: err}
	}
	var source authoredSource
	if prep == nil {
		source = resolve()
	} else {
		key := struct {
			Query values.QuerySpec
			Ref   values.Ref
			Rev   int64
		}{spec, ref, reader.Rev()}
		source = prepareValue(prep, in, "authored-source", subject.Ref(), key, resolve)
	}
	if source.err != nil {
		return in, source.err
	}
	in.Nav, in.Set = nil, &source.set
	if source.record != nil {
		in.Record = source.record
	}
	return in, nil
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
