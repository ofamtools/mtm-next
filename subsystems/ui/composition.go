package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const (
	paramCompositionKey      = "compositionKey"
	paramCompositionSpec     = "compositionSpec"
	paramViewTraits          = "viewTraits"
	ephemeralBuildContextKey = "__compositionBuildContext"
	maxCompiledCompositions  = 256
)

type compositionBuildContext struct {
	prep    *viewPreparation
	mounted *values.Region
}

type leafBuilder func(key string, in values.ViewInput, inRepeat bool) (ochazukeui.ViewNode, error)

// Assembly compiles and caches template definitions once per revision in
// ViewRegistry. Compiled compositions are immutable and safe for concurrent
// projection; regions store only pure-data keys, specs, and ViewTraits in ViewParams.
type composition struct {
	views       *ViewRegistry
	buildLeaf   func(string, values.ViewInput) (ochazukeui.ViewNode, error)
	cacheKey    string
	templateRef string
	root        *part
	templates   map[string]*part
	navigation  map[string]viewNavigation
	viewNavigation
	variants []variation
	traits   values.ViewTraits
	spec     values.Map
}

type viewNavigation struct {
	Scopes   []values.ScopeConfig `json:"scopes,omitempty"`
	ViewKeys []string             `json:"viewKeys,omitempty"`
}

func (c *composition) templateNavigation(ref string) viewNavigation {
	var result viewNavigation
	for ref != "" {
		nav := c.navigation[ref]
		result.Scopes = slices.Concat(result.Scopes, nav.Scopes)
		result.ViewKeys = slices.Concat(result.ViewKeys, nav.ViewKeys)
		part := c.templates[ref]
		if part == nil || part.When != "" || part.Repeat != "" || part.Body != nil || len(part.Stack)+len(part.Split) != 0 {
			break
		}
		ref = part.TemplateRef
	}
	return result
}

type variation struct {
	ForKind     string `json:"forKind,omitempty"`
	When        string `json:"when,omitempty"`
	TemplateRef string `json:"templateRef,omitempty"`
	guard       expr.Expr
}

type part struct {
	Stack       []*part           `json:"stack,omitempty"`
	Split       []*part           `json:"split,omitempty"`
	Repeat      string            `json:"repeat,omitempty"`
	When        string            `json:"when,omitempty"`
	TemplateRef string            `json:"templateRef,omitempty"`
	Tone        string            `json:"tone,omitempty"`
	ColorBy     string            `json:"colorBy,omitempty"`
	StatusField string            `json:"statusField,omitempty"`
	ToneMap     map[string]string `json:"toneMap,omitempty"`
	OwnTitle    bool              `json:"ownTitle,omitempty"`
	All         bool              `json:"all,omitempty"`
	Leaf        any               `json:"leaf,omitempty"`
	Body        *part             `json:"body,omitempty"`
	Else        *part             `json:"else,omitempty"`
	Pct         int               `json:"pct,omitempty"`
	MinWidth    int               `json:"minWidth,omitempty"`
	Border      string            `json:"border,omitempty"`
	Title       string            `json:"title,omitempty"`
	Gap         *int              `json:"gap,omitempty"`
	guard       expr.Expr
}

func (p *part) toMap() values.Map {
	if p == nil {
		return nil
	}
	out := values.Map{}
	if len(p.Stack) > 0 {
		kids := make([]any, len(p.Stack))
		for i, ch := range p.Stack {
			kids[i] = ch.toMap()
		}
		out["stack"] = kids
	}
	if len(p.Split) > 0 {
		kids := make([]any, len(p.Split))
		for i, ch := range p.Split {
			kids[i] = ch.toMap()
		}
		out["split"] = kids
	}
	if p.Repeat != "" {
		out["repeat"] = p.Repeat
	}
	if p.When != "" {
		out["when"] = p.When
	}
	if p.TemplateRef != "" {
		out["templateRef"] = p.TemplateRef
	}
	if p.Tone != "" {
		out["tone"] = p.Tone
	}
	if p.ColorBy != "" {
		out["colorBy"] = p.ColorBy
	}
	if p.StatusField != "" {
		out["statusField"] = p.StatusField
	}
	if len(p.ToneMap) > 0 {
		tm := values.Map{}
		for k, v := range p.ToneMap {
			tm[k] = v
		}
		out["toneMap"] = tm
	}
	if p.OwnTitle {
		out["ownTitle"] = true
	}
	if p.All {
		out["all"] = true
	}
	if p.Leaf != nil {
		if m, ok := p.Leaf.(values.Map); ok {
			out["leaf"] = values.CopyJSONMap(m)
		} else {
			out["leaf"] = p.Leaf
		}
	}
	if p.Body != nil {
		out["body"] = p.Body.toMap()
	}
	if p.Else != nil {
		out["else"] = p.Else.toMap()
	}
	if p.Pct > 0 {
		out["pct"] = p.Pct
	}
	if p.MinWidth > 0 {
		out["minWidth"] = p.MinWidth
	}
	if p.Border != "" {
		out["border"] = p.Border
	}
	if p.Title != "" {
		out["title"] = p.Title
	}
	if p.Gap != nil {
		out["gap"] = *p.Gap
	}
	return out
}

func (c *composition) pureSpec() (values.Map, string) {
	spec := values.Map{}
	if c.templateRef != "" {
		spec["templateRef"] = c.templateRef
	}
	if len(c.variants) > 0 {
		vars := make([]any, len(c.variants))
		for i, v := range c.variants {
			m := values.Map{}
			if v.ForKind != "" {
				m["forKind"] = v.ForKind
			}
			if v.When != "" {
				m["when"] = v.When
			}
			if v.TemplateRef != "" {
				m["templateRef"] = v.TemplateRef
			}
			vars[i] = m
		}
		spec["variants"] = vars
	}
	if len(c.templates) > 0 {
		tpls := make(values.Map, len(c.templates))
		for ref, root := range c.templates {
			tpls[ref] = root.toMap()
		}
		spec["templates"] = tpls
	}
	raw, _ := json.Marshal(spec)
	sum := sha256.Sum256(raw)
	return spec, hex.EncodeToString(sum[:8])
}

func compileCompositionSpec(spec values.Map, views *ViewRegistry) (*composition, error) {
	var data struct {
		TemplateRef string           `json:"templateRef,omitempty"`
		Variants    []variation      `json:"variants,omitempty"`
		Templates   map[string]*part `json:"templates,omitempty"`
	}
	if err := decodeRecordJSON(spec, &data); err != nil {
		return nil, err
	}
	c := &composition{
		views:       views,
		templateRef: data.TemplateRef,
		variants:    data.Variants,
		templates:   data.Templates,
	}
	if c.templates == nil {
		c.templates = make(map[string]*part)
	}
	for i, v := range c.variants {
		guard, err := expr.Parse(v.When)
		if err != nil {
			return nil, err
		}
		c.variants[i].guard = guard
	}
	for _, root := range c.templates {
		if err := compilePartGuards(root); err != nil {
			return nil, err
		}
	}
	c.root = c.templates[c.templateRef]
	if c.templateRef != "" {
		c.traits = c.computeTraits(views)
	}
	return c, nil
}

func compilePartGuards(p *part) error {
	if p == nil {
		return nil
	}
	if p.When != "" || p.Repeat != "" {
		guard, err := expr.Parse(p.When)
		if err != nil {
			return err
		}
		p.guard = guard
	}
	for _, kids := range [][]*part{p.Stack, p.Split, {p.Body, p.Else}} {
		for _, child := range kids {
			if err := compilePartGuards(child); err != nil {
				return err
			}
		}
	}
	return nil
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

func compositionLookupKey(registryRev uint64, readerRev int64, viewRef, templateRef string, outlineRefs []string) string {
	var b strings.Builder
	b.WriteString("r")
	b.WriteString(strconv.FormatUint(registryRev, 10))
	b.WriteString(":g")
	b.WriteString(strconv.FormatInt(readerRev, 10))
	b.WriteString(":v=")
	b.WriteString(url.QueryEscape(viewRef))
	b.WriteString(":t=")
	b.WriteString(url.QueryEscape(templateRef))
	if len(outlineRefs) > 0 {
		b.WriteString(":o=")
		for i, ref := range outlineRefs {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(url.QueryEscape(ref))
		}
	}
	return b.String()
}

func (r *ViewRegistry) lookupComposition(key string) (*composition, bool) {
	if r == nil || key == "" {
		return nil, false
	}
	r.mu.RLock()
	c, ok := r.compositions[key]
	r.mu.RUnlock()
	return c, ok
}

func (r *ViewRegistry) storeComposition(key string, c *composition) *composition {
	if r == nil || key == "" || c == nil {
		return c
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.compositions[key]; ok {
		return existing
	}
	if r.compositions == nil {
		r.compositions = make(map[string]*composition)
	}
	if len(r.compOrder) >= maxCompiledCompositions {
		evict := r.compOrder[0]
		r.compOrder = r.compOrder[1:]
		delete(r.compositions, evict)
	}
	r.compositions[key] = c
	r.compOrder = append(r.compOrder, key)
	return c
}

func (r *ViewRegistry) getOrCompileComposition(key string, compile func() (*composition, error)) (*composition, error) {
	if c, ok := r.lookupComposition(key); ok {
		return c, nil
	}
	c, err := compile()
	if err != nil {
		return nil, err
	}
	return r.storeComposition(key, c), nil
}

func (r *ViewRegistry) compositionForInput(in values.ViewInput) *composition {
	key, _ := in.Params[paramCompositionKey].(string)
	if key != "" {
		if c, found := r.lookupComposition(key); found {
			return c
		}
	}
	if spec, ok := in.Params[paramCompositionSpec].(values.Map); ok && len(spec) > 0 {
		if key != "" && r != nil {
			c, err := r.getOrCompileComposition(key, func() (*composition, error) {
				return compileCompositionSpec(spec, r)
			})
			if err == nil {
				return c
			}
		} else if c, err := compileCompositionSpec(spec, r); err == nil {
			return c
		}
	}
	c, _ := in.Params["composition"].(*composition)
	return c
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
	var outlineRefs []string
	if rc.Outline != nil {
		outlineRefs = rc.Outline.TemplateRefs()
	}
	if len(outlineRefs) == 0 && rc.ViewRef == "" && rc.TemplateRef == "" {
		return nil
	}
	var views *ViewRegistry
	var regRev uint64
	if a.loader != nil && a.loader.views != nil {
		views = a.loader.views
		regRev = views.Revision()
	}
	var readerRev int64
	if a.reader != nil {
		readerRev = a.reader.Rev()
	}
	viewRef, templateRef := rc.ViewRef, rc.TemplateRef
	lookupKey := compositionLookupKey(regRev, readerRev, viewRef, templateRef, outlineRefs)
	compile := func() (*composition, error) {
		refs := append([]string(nil), outlineRefs...)
		c := &composition{views: views, templates: make(map[string]*part)}
		resolvedTemplate := templateRef
		if viewRef != "" {
			var view struct {
				TemplateRef string
				Variants    []variation
				viewNavigation
			}
			if err := definition(a.reader, "view", viewRef, &view); err != nil {
				return nil, err
			}
			c.variants = view.Variants
			c.viewNavigation = view.viewNavigation
			for i, v := range c.variants {
				guard, err := expr.Parse(v.When)
				if err != nil {
					return nil, err
				}
				c.variants[i].guard = guard
				refs = append(refs, v.TemplateRef)
			}
			if resolvedTemplate == "" {
				resolvedTemplate = view.TemplateRef
			}
			if resolvedTemplate == "" {
				return nil, fmt.Errorf("view %q needs a templateRef", viewRef)
			}
		}
		if resolvedTemplate != "" {
			refs = append(refs, resolvedTemplate)
		}
		for _, ref := range refs {
			if err := c.load(a.reader, ref); err != nil {
				return nil, err
			}
		}
		c.templateRef = resolvedTemplate
		c.root = c.templates[resolvedTemplate]
		if resolvedTemplate != "" {
			c.traits = c.computeTraits(views)
		}
		var hash string
		c.spec, hash = c.pureSpec()
		c.cacheKey = lookupKey + "#h=" + hash
		return c, nil
	}
	var (
		c   *composition
		err error
	)
	if views != nil {
		c, err = views.getOrCompileComposition(lookupKey, compile)
		if err == nil && c != nil && c.cacheKey != "" {
			views.storeComposition(c.cacheKey, c)
		}
	} else {
		c, err = compile()
	}
	if err != nil {
		return err
	}
	if rc.TemplateRef == "" && c.templateRef != "" {
		rc.TemplateRef = c.templateRef
	}
	if rc.TemplateRef != "" {
		rc.ViewKey = "composition"
		if a.compositions == nil {
			a.compositions = make(map[string]*composition)
		}
		a.compositions[rc.ID] = c
	}
	rc.ViewParams = maps.Clone(rc.ViewParams)
	if rc.ViewParams == nil {
		rc.ViewParams = values.Map{}
	}
	delete(rc.ViewParams, "composition")
	rc.ViewParams[paramCompositionKey] = c.cacheKey
	rc.ViewParams[paramCompositionSpec] = values.CopyJSONMap(c.spec)
	if rc.TemplateRef != "" && !c.traits.IsZero() {
		rc.ViewParams[paramViewTraits] = c.traits.ToMap()
	} else {
		delete(rc.ViewParams, paramViewTraits)
	}
	return nil
}

func (c *composition) computeTraits(views *ViewRegistry) values.ViewTraits {
	base := c.partTraits(c.root, views, map[string]bool{})
	if len(c.variants) == 0 {
		return base
	}
	byKind := make(map[string]values.ViewTraits)
	unconditionalKind := make(map[string]bool)
	var globalConditional values.ViewTraits
	globalUnconditional := false
	for _, v := range c.variants {
		vt := c.partTraits(c.templates[v.TemplateRef], views, map[string]bool{})
		if v.ForKind == "" {
			if v.When == "" {
				base = globalConditional.Merge(vt)
				globalUnconditional = true
				break
			}
			globalConditional = globalConditional.Merge(vt)
			continue
		}
		if unconditionalKind[v.ForKind] {
			continue
		}
		if prev, ok := byKind[v.ForKind]; ok {
			byKind[v.ForKind] = prev.Merge(vt)
		} else {
			byKind[v.ForKind] = globalConditional.Merge(vt)
		}
		if v.When == "" {
			unconditionalKind[v.ForKind] = true
		}
	}
	if !globalUnconditional && !globalConditional.IsZero() {
		base = base.Merge(globalConditional)
	}
	for kind, traits := range byKind {
		if !unconditionalKind[kind] {
			byKind[kind] = traits.Merge(base)
		}
	}
	if len(byKind) > 0 {
		base.ByKind = byKind
	}
	return base
}

func (c *composition) partTraits(p *part, views *ViewRegistry, seen map[string]bool) values.ViewTraits {
	if p == nil {
		return values.ViewTraits{}
	}
	if p.TemplateRef != "" {
		if seen[p.TemplateRef] {
			return values.ViewTraits{}
		}
		seen[p.TemplateRef] = true
		defer delete(seen, p.TemplateRef)
		return c.partTraits(c.templates[p.TemplateRef], views, seen)
	}
	// Repeated items project collection rows rather than region-level leaf views.
	if p.Repeat != "" {
		return values.ViewTraits{}
	}
	if p.When != "" {
		return c.partTraits(p.Body, views, seen).Merge(c.partTraits(p.Else, views, seen))
	}
	if leaf, ok := p.Leaf.(values.Map); ok {
		key := values.Args(leaf).String("viewKey", "")
		if views != nil {
			return views.Traits(key)
		}
		return values.DefaultViewTraits(key)
	}
	var out values.ViewTraits
	for _, kids := range [][]*part{p.Stack, p.Split} {
		for _, child := range kids {
			out = out.Merge(c.partTraits(child, views, seen))
		}
	}
	return out
}

func (c *composition) load(reader values.GraphReader, ref string) error {
	if prev, seen := c.templates[ref]; seen {
		if prev == nil {
			return fmt.Errorf("cyclic template reference %q", ref)
		}
		return nil
	}
	c.templates[ref] = nil
	var t struct {
		Root *part
		viewNavigation
	}
	if err := definition(reader, "template", ref, &t); err != nil {
		return err
	}
	if err := c.resolve(reader, t.Root); err != nil {
		return fmt.Errorf("template %q: %w", ref, err)
	}
	c.templates[ref] = t.Root
	if len(t.Scopes)+len(t.ViewKeys) > 0 {
		if c.navigation == nil {
			c.navigation = make(map[string]viewNavigation)
		}
		c.navigation[ref] = t.viewNavigation
	}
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

func (r *ViewRegistry) prepareComposition(in values.ViewInput, mounted *values.Region, prep *viewPreparation) {
	in.Params[ephemeralBuildContextKey] = compositionBuildContext{prep: prep, mounted: mounted}
}

func (r *ViewRegistry) compositionProjectionState(reg values.Region) any {
	views := reg.ActiveInteractiveViews()
	if len(views) == 0 {
		return nil
	}
	var states []any
	for _, key := range views {
		adapter, ok := r.Lookup(key)
		if !ok {
			continue
		}
		fn, ok := adapter.(AdapterFunc)
		if !ok || fn.projectionState == nil {
			continue
		}
		states = append(states, fn.projectionState(reg))
	}
	switch len(states) {
	case 0:
		return nil
	case 1:
		return states[0]
	default:
		return states
	}
}

func (c *composition) activeTemplate(rec values.Record) string {
	for _, variant := range c.variants {
		if (variant.ForKind == "" || variant.ForKind == rec.Kind()) && variant.guard.Eval(rec.Raw()) {
			return variant.TemplateRef
		}
	}
	return c.templateRef
}

func (c *composition) navigationFor(rec values.Record) values.TemplateNavigation {
	template := c.templateNavigation(c.activeTemplate(rec))
	return values.TemplateNavigation{
		Scopes: slices.Concat(c.Scopes, template.Scopes), ViewKeys: slices.Concat(c.ViewKeys, template.ViewKeys),
	}
}

func (r *ViewRegistry) buildComposition(in values.ViewInput) (ochazukeui.ViewNode, error) {
	var ctx compositionBuildContext
	if raw, ok := in.Params[ephemeralBuildContextKey].(compositionBuildContext); ok {
		ctx = raw
		in.Params = maps.Clone(in.Params)
		delete(in.Params, ephemeralBuildContextKey)
	}
	c := r.compositionForInput(in)
	if c == nil || c.root == nil {
		return ochazukeui.ViewNode{}, fmt.Errorf("composition needs a viewRef or templateRef")
	}
	rec, _ := inputRecord(in)
	root := c.root
	if active := c.activeTemplate(rec); active != c.templateRef {
		root = c.templates[active]
	}
	buildLeaf := func(leafKey string, leafIn values.ViewInput, inRepeat bool) (ochazukeui.ViewNode, error) {
		delete(leafIn.Params, ephemeralBuildContextKey)
		if !inRepeat && ctx.mounted != nil && leafKey == "paint" && leafIn.Paint == nil {
			paintState := ctx.mounted.PaintState()
			leafIn.Paint = &paintState
		}
		if ctx.prep != nil {
			if !inRepeat {
				if ctx.prep.current == nil {
					ctx.prep.current = make(map[preparationKey]preparedValue)
				}
				childPrep := *ctx.prep
				childPrep.view = leafKey
				childPrep.id = nodeID(leafIn, leafKey)
				return r.build(leafKey, leafIn, &childPrep)
			}
			return r.build(leafKey, leafIn, ctx.prep)
		}
		if c.buildLeaf != nil {
			return c.buildLeaf(leafKey, leafIn)
		}
		return r.Build(leafKey, leafIn)
	}
	id := nodeID(in, "composition")
	n, err := c.render(root, id, in, buildLeaf, false)
	if n.Kind == "" {
		n = withRecordTheme(textNode(id, "", ""), in)
	}
	return n, err
}

func (c *composition) render(p *part, id string, in values.ViewInput, buildLeaf leafBuilder, inRepeat bool) (ochazukeui.ViewNode, error) {
	if p == nil {
		return ochazukeui.ViewNode{}, nil
	}
	if p.TemplateRef != "" {
		return c.render(c.templates[p.TemplateRef], id, in, buildLeaf, inRepeat)
	}
	rec, _ := inputRecord(in)
	if p.When != "" {
		if !p.guard.Eval(rec.Raw()) {
			return c.render(p.Else, id, in, buildLeaf, inRepeat)
		}
		if p.Repeat == "" {
			return c.render(p.Body, id, in, buildLeaf, inRepeat)
		}
	}
	switch leaf := p.Leaf.(type) {
	case string:
		n := textNode(id, interpolate(leaf, rec), p.Tone)
		if !rec.Ref().IsZero() {
			n.Scope = rec.Kind()
			n.Ref = coreRef(rec.Ref())
		}
		return withRecordTheme(applyPartChrome(n, p, rec), in), nil
	case values.Map:
		in.Params = maps.Clone(in.Params)
		if in.Params == nil {
			in.Params = values.Map{}
		}
		key := values.Args(leaf).String("viewKey", "")
		for k, v := range leaf {
			if k == "viewKey" || k == "viewParams" {
				continue
			}
			in.Params[k] = v
		}
		if params, ok := leaf["viewParams"].(values.Map); ok {
			maps.Copy(in.Params, params)
		}
		in.Params["id"] = id
		var (
			node ochazukeui.ViewNode
			err  error
		)
		if buildLeaf != nil {
			node, err = buildLeaf(key, in, inRepeat)
		} else if c.buildLeaf != nil {
			node, err = c.buildLeaf(key, in)
		} else {
			node, err = c.views.Build(key, in)
		}
		return applyPartChrome(node, p, rec), err
	}
	gap := 1
	if p.Gap != nil {
		gap = max(0, *p.Gap)
	}
	n := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Gap: gap}
	add := func(key string, child *part, scope values.ViewInput, repeated bool) error {
		node, err := c.render(child, id+"/"+key, scope, buildLeaf, repeated)
		if node.Kind != "" {
			n.Children = append(n.Children, node)
		}
		return err
	}
	if p.Repeat != "" {
		seen := make(map[values.Ref]int)
		for i, row := range repeatRows(in, rec, p.Repeat, p.All) {
			key := strconv.Itoa(i)
			if ref := row.Ref(); !ref.IsZero() {
				key = url.PathEscape(ref.String()) + "@" + strconv.Itoa(seen[ref])
				seen[ref]++
			}
			if err := add(key, p.Body, templateRecordInput(in, row), true); err != nil {
				return n, err
			}
		}
	} else if p.Split != nil {
		rendered := make([]ochazukeui.ViewNode, 0, len(p.Split))
		pcts := make([]int, 0, len(p.Split))
		minWidths := make([]int, 0, len(p.Split))
		hasResponsive := false
		for i, child := range p.Split {
			node, err := c.render(child, id+"/"+strconv.Itoa(i), in, buildLeaf, inRepeat)
			if err != nil {
				return n, err
			}
			if node.Kind == "" {
				continue
			}
			rendered = append(rendered, node)
			pcts = append(pcts, child.Pct)
			minWidths = append(minWidths, child.MinWidth)
			if child.Pct > 0 || child.MinWidth > 0 {
				hasResponsive = true
			}
		}
		if hasResponsive {
			availW := values.Args(in.Params).Int("width", 0)
			n = packResponsiveColumns(rendered, pcts, minWidths, availW, gap)
			n.ID = id
		} else {
			n.Kind = ochazukeui.KindHStack
			n.Children = rendered
		}
	} else {
		for i, child := range p.Stack {
			node, err := c.render(child, id+"/"+strconv.Itoa(i), in, buildLeaf, inRepeat)
			if err != nil {
				return n, err
			}
			if node.Kind == "" {
				continue
			}
			if child.Pct > 0 {
				node.Box.Flex = child.Pct
			}
			n.Children = append(n.Children, node)
		}
	}
	return withRecordTheme(applyPartChrome(n, p, rec), in), nil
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

func repeatRows(in values.ViewInput, rec values.Record, key string, all bool) []values.Record {
	if key == "items" {
		if all {
			return inputSet(in).Items()
		}
		set, _ := viewportSet(in)
		return set.Items()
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
func (r *ViewRegistry) templateLabel(in values.ViewInput, rec values.Record, ref string) string {
	c := r.compositionForInput(in)
	if c == nil || c.templates[ref] == nil {
		return rec.Title()
	}
	buildLeaf := func(leafKey string, leafIn values.ViewInput, _ bool) (ochazukeui.ViewNode, error) {
		return r.Build(leafKey, leafIn)
	}
	root, err := c.render(c.templates[ref], "label", templateRecordInput(in, rec), buildLeaf, true)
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

// SurfaceView describes a resolved polymorphic surface template (record.card,
// record.chip, record.row) for one record.
type SurfaceView struct {
	ViewID      string
	TemplateRef string
	ForKind     string
	When        string
	Custom      bool
}

// ResolveSurfaceView resolves whether viewID (e.g. "record.card", "record.chip",
// "record.row") declares a custom kind-overloaded variant or non-default
// templateRef for rec while ui.customTemplates is enabled.
func ResolveSurfaceView(reader values.GraphReader, viewID string, rec values.Record) (SurfaceView, bool) {
	return resolveSurfaceViewWithParams(reader, viewID, rec, nil)
}

// ResolveSurfaceTemplate compiles the polymorphic template resolved for viewID
// and rec when a custom kind-specific variant or non-default templateRef applies
// and ui.customTemplates is enabled.
func ResolveSurfaceTemplate(reader values.GraphReader, viewID string, rec values.Record) (*composition, bool) {
	return resolveSurfaceTemplateWithRegistry(reader, nil, viewID, rec, nil)
}
