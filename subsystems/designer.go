package subsystems

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// A designer belongs to a page instance. Actions return the updated session
// in that page, so navigating between editors never exchanges their drafts.
type designer struct {
	sandbox       designSandbox
	tabs          []designTab
	active        int
	pinned        bool
	target, host  string
	current       values.Record
	choices       []values.Record
	offset        int
	catalog       values.CatalogReader
	path          []string
	positions     []int
	cursor        int
	panel, notice string
	preview       values.Ref
	subject       *values.Ref
	sample        values.Page
}

type designTab struct {
	Title, Kind, Initial, Preview string
	Region                        values.Map
	Labels                        []string
}

func (p *Prototype) registerDesignerSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["designer.open"] = p.openDesigner
	for _, action := range []string{"tab", "move", "enter", "back", "edit", "set", "save", "copy", "diff", "json", "undo", "replay", "discard", "probe", "select", "pin", "refresh", "subject"} {
		steps["designer."+action] = func(rs values.RunState, a values.Args) values.RunState { return p.design(rs, action, a) }
	}
}

func (p *Prototype) openDesigner(rs values.RunState, a values.Args) values.RunState {
	page, err := p.ui.Open(values.Route{View: a.String("view", "designer")})
	if err != nil {
		return rs.Fail(err)
	}
	region, _ := page.FocusedRegion()
	params := values.Args(region.ViewParams())
	d := designer{sandbox: designSandbox{GraphReader: p.reader}, host: region.ID(), catalog: p.catalog.Reader()}
	target, ok := page.RegionByID(page.ID() + "/" + params.String("previewTarget", ""))
	if !ok {
		return rs.Fail(fmt.Errorf("designer preview target not found"))
	}
	d.target = target.ID()
	raw, err := json.Marshal(params["tabs"])
	if err != nil {
		return rs.Fail(err)
	}
	if err = json.Unmarshal(raw, &d.tabs); err != nil || len(d.tabs) == 0 {
		return rs.Fail(fmt.Errorf("designer needs tabs: %v", err))
	}
	if ref, ok := a.Ref("ref"); ok {
		d.subject = &ref
	}
	ref := values.Ref{Kind: d.tabs[0].Kind, ID: d.tabs[0].Initial}
	if def, ok := a.Ref("definition"); ok {
		ref = def
	}
	if err = d.selectRef(ref); err != nil {
		return rs.Fail(err)
	}
	d.refresh(p)
	return d.show(rs.WithScreen(rs.Screen().OpenTab(page)))
}

func (d *designer) selectRef(ref values.Ref) error {
	idx := slices.IndexFunc(d.tabs, func(t designTab) bool { return t.Kind == ref.Kind })
	if idx < 0 {
		idx = slices.IndexFunc(d.tabs, func(t designTab) bool { return t.Preview == "records" })
	}
	if idx < 0 {
		return fmt.Errorf("no inspector for %s", ref)
	}
	rec, err := d.sandbox.Load(ref)
	if err != nil {
		return err
	}
	d.active, d.current, d.cursor, d.path, d.positions, d.panel = idx, rec, 0, nil, nil, ""
	return nil
}

func (d *designer) list(focus values.Ref) error {
	t := d.tabs[d.active]
	var choices []values.Record
	if t.Preview == "records" {
		for _, region := range d.sample.Regions() {
			for _, r := range region.Nav().Items().Items() {
				choices = append(choices, r)
			}
		}
	} else {
		set, err := d.sandbox.Query(values.QuerySpec{Kind: t.Kind})
		if err != nil {
			return err
		}
		choices = set.Items()
	}
	if t.Kind != "" && focus.Kind != t.Kind {
		focus = values.Ref{Kind: t.Kind, ID: t.Initial}
	}
	d.cursor = max(0, slices.IndexFunc(choices, func(r values.Record) bool { return r.Ref() == focus }))
	d.choices, d.current, d.path, d.positions, d.panel = choices, values.Record{}, nil, nil, ""
	return nil
}

func (d *designer) refresh(p *Prototype) {
	t := d.tabs[d.active]
	if !d.pinned && t.Preview != "" && t.Preview != "records" && !d.current.Ref().IsZero() {
		d.preview = d.current.Ref()
	}
	page, err := d.loadSample(p)
	d.sample = page
	if err != nil {
		d.notice = err.Error()
	}
}

func (d designer) loadSample(p *Prototype) (values.Page, error) {

	for _, t := range d.tabs {
		if t.Kind != d.preview.Kind {
			continue
		}
		r, err := d.sandbox.Load(d.preview)
		if err != nil {
			return values.Page{}, err
		}
		var cfg values.PageConfig
		if t.Preview == "page" {
			cfg, err = values.DecodePageConfig(r)
		} else {
			spec := values.CopyJSONMap(t.Region)
			if spec == nil {
				return values.Page{}, fmt.Errorf("%s needs a sample region", t.Title)
			}
			spec[t.Preview] = r.Ref().ID
			raw, e := json.Marshal(spec)
			if e != nil {
				return values.Page{}, e
			}
			cfg = values.PageConfig{ID: r.Ref().ID, Title: r.Title(), Regions: make([]values.RegionConfig, 1)}
			err = json.Unmarshal(raw, &cfg.Regions[0])
		}
		if err != nil {
			return values.Page{}, err
		}
		return p.ui.Preview(d.sandbox, cfg, values.Route{View: cfg.ID, Ref: d.subject})
	}
	return values.Page{}, fmt.Errorf("select a definition to preview")
}

func (d designer) show(rs values.RunState) values.RunState {
	s := rs.Screen().UpdateRegion(d.target, func(r values.Region) values.Region {
		return r.WithViewParams(values.Map{"samplePage": d.sample, "markdown": d.notice})
	})
	s = s.UpdateRegion(d.host, func(r values.Region) values.Region {
		return r.WithViewParams(values.Map{"design": d, "markdown": d.markdown(max(3, min(10, rs.Screen().Size().Height-16)))})
	})
	return rs.WithScreen(s)
}

func (d *designer) save(p *Prototype, id string) error {
	if d.current.Ref().IsZero() {
		return fmt.Errorf("choose a definition first")
	}
	rec := d.current
	ref := rec.Ref()
	if id != "" {
		raw := rec.Raw()
		raw["id"] = id
		next, err := p.config.Create(rec.Kind(), raw)
		if err != nil {
			return err
		}
		return d.selectRef(next.Ref())
	}
	patch := d.sandbox.changed(ref)
	if len(patch) == 0 {
		return fmt.Errorf("no changes to %s", ref)
	}
	live, err := p.reader.Load(ref)
	if err != nil {
		return err
	}
	original := d.sandbox.original(ref).Raw()
	latest := live.Raw()
	for key := range patch {
		if !reflect.DeepEqual(original[key], latest[key]) {
			return fmt.Errorf("%s.%s changed since editing began", ref, key)
		}
	}
	saved, err := live.Patch(patch)
	if err != nil {
		return err
	}
	d.sandbox = d.sandbox.forget(ref)
	d.current = saved.Record().Sample(d.sandbox)
	d.path, d.positions, d.cursor = nil, nil, 0
	return nil
}

func (p *Prototype) design(rs values.RunState, action string, a values.Args) values.RunState {
	page := rs.Screen().Top().Page()
	var d designer
	for _, r := range page.Regions() {
		if state, ok := r.ViewParams()["design"].(designer); ok {
			d = state
			break
		}
	}
	if len(d.tabs) == 0 {
		return rs.Fail(fmt.Errorf("open a designer first"))
	}
	d.notice = ""
	if action != "move" {
		d.offset = 0
	}
	var err error
	var listed values.Ref
	if d.current.Ref().IsZero() && d.cursor < len(d.choices) {
		listed = d.choices[d.cursor].Ref()
	}
	switch action {
	case "subject":
		if _, ok := a["value"]; !ok {
			return d.prompt(rs, "subject", "Sample record • kind:id", "")
		}
		if a.String("value", "") == "" {
			d.subject = nil
		} else if ref, ok := a.Ref("value"); ok {
			d.subject = &ref
		} else {
			return rs.Fail(fmt.Errorf("enter kind:id"))
		}
	case "select":
		ref, ok := a.Ref("definition")
		if !ok {
			return rs.Fail(fmt.Errorf("supply a definition reference"))
		}
		err = d.selectRef(ref)
	case "tab":
		d.active = (d.active + 1) % len(d.tabs)
		err = d.list(d.current.Ref())
	case "move":
		if d.panel != "" {
			d.offset = max(0, d.offset+a.Int("delta", 1))
			return d.show(rs)
		}
		n := len(d.rows())
		if n > 0 {
			d.cursor = (d.cursor + n + a.Int("delta", 1)%n) % n
		}
		return d.show(rs)
	case "back":
		if d.panel != "" {
			d.panel = ""
		} else if n := len(d.path); n > 0 {
			d.path, d.cursor, d.positions = d.path[:n-1], d.positions[n-1], d.positions[:n-1]
		} else {
			err = d.list(d.current.Ref())
		}
	case "enter", "edit":
		if d.current.Ref().IsZero() {
			if d.cursor < len(d.choices) {
				err = d.selectRef(d.choices[d.cursor].Ref())
			}
		} else if field, ok := d.selected(""); ok {
			if action == "enter" && isContainer(field.Value) {
				d.path = append(slices.Clone(d.path), field.Name)
				d.positions = append(slices.Clone(d.positions), d.cursor)
				d.cursor = 0
			} else if field.IsToggle() {
				err = d.set(field, field.ToggleValue())
			} else {
				return d.prompt(rs, "set", field.Name, field.DisplayText())
			}
		}
	case "set":
		field, ok := d.selected(a.String("field", ""))
		if !ok {
			return rs.Fail(fmt.Errorf("select a field"))
		}
		value, e := field.ParseText(a.String("value", ""))
		if ref, ok := value.(values.Ref); ok {
			if _, typed := field.Value.(values.Ref); !typed {
				value = field.RefText(ref)
			}
		}
		if e != nil {
			return rs.Fail(e)
		}
		err = d.set(field, value)
	case "diff", "json":
		if d.panel == action {
			d.panel = ""
		} else {
			d.panel = action
		}
		return d.show(rs)
	case "save", "copy":
		id := ""
		if action == "copy" {
			if _, ok := a["value"]; !ok {
				return d.prompt(rs, "copy", "Save copy as", "")
			}
			id = strings.TrimSpace(a.String("value", ""))
			if id == "" {
				return rs.Fail(fmt.Errorf("enter a new ID"))
			}
		}
		err = d.save(p, id)
		if err == nil {
			d.notice = "Saved " + d.current.Ref().String()
			rs = rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()))
		}
	case "pin":
		d.pinned = !d.pinned
	case "undo", "replay":
		count := d.sandbox.applied - 1
		if action == "replay" {
			count = len(d.sandbox.history)
		}
		d.sandbox = d.sandbox.replay(count)
		d.path, d.positions, d.cursor = nil, nil, 0
	case "discard":
		d.sandbox = designSandbox{GraphReader: p.reader}
		d.path, d.positions, d.cursor, d.panel = nil, nil, 0, ""
		d.notice = "All drafts discarded"
	case "probe":
		if _, ok := a["value"]; !ok {
			return d.prompt(rs, "probe", "Test preview keys", "")
		}
		before, after := d.sandbox.bindings()
		keys := a.String("value", "")
		rule, ok := p.PreviewBinding(values.NewScreen(d.sample, "", rs.Screen().Size()), before, after, strings.Fields(keys))
		d.notice = keys + " · unbound"
		if ok {
			d.notice = keys + " · " + rule.Verb
		}
		return d.show(rs)
	}
	shouldRefresh := action == "undo" || action == "replay" || action == "discard" || action == "refresh"
	if shouldRefresh && !d.current.Ref().IsZero() {
		d.current, err = d.sandbox.Load(d.current.Ref())
	}
	if err != nil {
		return rs.Fail(err)
	}
	d.refresh(p)
	if shouldRefresh && d.current.Ref().IsZero() {
		if err := d.list(listed); err != nil {
			return rs.Fail(err)
		}
	}
	return d.show(rs)
}

func (d designer) prompt(rs values.RunState, action, label, value string) values.RunState {
	return rs.Invoke(values.Command{Verb: "input.open", Args: values.Args{"label": label, "initial": value, "submitVerb": "designer." + action, "submitField": "value"}})
}
