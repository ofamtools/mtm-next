package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

type studioPreviewBadge struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

type studioPreviewRow struct {
	Badge  string `json:"badge,omitempty"`
	Tone   string `json:"tone,omitempty"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Meta   string `json:"meta,omitempty"`
}

type studioPreviewSection struct {
	ID       string               `json:"id,omitempty"`
	Title    string               `json:"title,omitempty"`
	Subtitle string               `json:"subtitle,omitempty"`
	Tone     string               `json:"tone,omitempty"`
	Badges   []studioPreviewBadge `json:"badges,omitempty"`
	Rows     []studioPreviewRow   `json:"rows,omitempty"`
	Markdown string               `json:"markdown,omitempty"`
	Empty    string               `json:"empty,omitempty"`
}

type verbDryRunResult struct {
	verbID     string
	subjectRef values.Ref
	steps      []values.StepTrace
	dirty      []values.Ref
	effects    int
	err        string
}

type studioProbeResult struct {
	keys          string
	original      string
	rebound       string
	summary       string
	guardVerdict  string
	hasComparison bool
}

type studioPreviewResult struct {
	samplePage values.Page
	sections   []studioPreviewSection
	notice     string
	noticeTone string
	emptyText  string
}

// previewReader opens cfg over any GraphReader (such as *studioSandbox or a
// synthetic noun overlay), applying source's clock and focusing route.Ref.
func (p *Prototype) previewReader(source sampleSource, reader values.GraphReader, cfg values.PageConfig, route values.Route) (values.Page, error) {
	settings := layeredSettings{first: p.hostSettings, then: config.SettingsIn(reader)}
	page, err := ui.NewConfigured(reader, settings, source.pages).Preview(reader, cfg, route)
	if err != nil {
		return values.Page{}, err
	}
	if route.Ref != nil && !route.Ref.IsZero() {
		target := *route.Ref
		page = page.WithRegions(func(r values.Region) values.Region {
			if r.Kind() == values.RegionList || r.Kind() == values.RegionNav {
				return r.FocusChoice(target)
			}
			return r
		})
	}
	if !source.at.IsZero() {
		page = page.WithRegions(func(r values.Region) values.Region {
			return r.WithViewParams(values.Map{"now": source.at})
		})
	}
	return page, nil
}

// projectSampleNode compiles a live preview Page into a non-focusable JSON
// ViewNode map accepted by ui.buildStudioPreview's previewNode parameter.
func (p *Prototype) projectSampleNode(sample values.Page, theme string, size values.Size) (map[string]any, bool) {
	if sample.ID() == "" {
		return nil, false
	}
	if size.Width <= 0 || size.Height <= 0 {
		size = values.Size{Width: 80, Height: 24}
	}
	if theme == "" {
		theme = "default"
	}
	tree := ui.NewConfigured(sample.Reader(), sample.Settings(), p.config.Pages()).Project(values.NewScreen(sample, theme, size))
	raw, err := json.Marshal(tree.Root())
	if err != nil {
		return nil, false
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, false
	}
	rootKids, _ := root["children"].([]any)
	if len(rootKids) == 0 {
		return nil, false
	}
	pageNode, ok := rootKids[0].(map[string]any)
	if !ok {
		return nil, false
	}
	pageKids, _ := pageNode["children"].([]any)
	content := make([]any, 0, len(pageKids))
	for _, item := range pageKids {
		ch, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := ch["id"].(string)
		if id == "tabs" || id == "trail" || strings.HasPrefix(id, "chrome") {
			continue
		}
		content = append(content, sanitizeSampleNodeMap(ch, "studio-sample/"))
	}
	if len(content) == 0 {
		return sanitizeSampleNodeMap(pageNode, "studio-sample/"), true
	}
	if len(content) == 1 {
		single := content[0].(map[string]any)
		box, _ := single["box"].(map[string]any)
		if box == nil {
			box = map[string]any{}
		}
		box["flex"] = 1
		single["box"] = box
		return single, true
	}
	return map[string]any{
		"id":       "studio-sample/" + sample.ID(),
		"kind":     "vstack",
		"title":    sample.Title(),
		"box":      map[string]any{"flex": 1},
		"children": content,
	}, true
}

func sanitizeSampleNodeMap(n map[string]any, prefix string) map[string]any {
	if id, _ := n["id"].(string); id != "" {
		n["id"] = prefix + id
	}
	delete(n, "focusable")
	if kids, ok := n["children"].([]any); ok {
		for i, item := range kids {
			if ch, ok := item.(map[string]any); ok {
				kids[i] = sanitizeSampleNodeMap(ch, prefix)
			}
		}
		n["children"] = kids
	}
	return n
}

// buildPreview dispatches across the 4 Studio preview modes:
// 1. Pages/Views/Scopes/Templates -> live p.previewReader samplePage
// 2. Verbs -> Signature + Pipeline + Static Checks + Dry-Run Trace cards
// 3. Bindings -> Dispatch Summary + Competing/Shadowing Rules + Live Key Probe cards
// 4. Nouns -> live stacked Table + Show over drafted Schema(kind)
func (d *designer) buildPreview(p *Prototype, size values.Size) studioPreviewResult {
	target := d.preview
	if target.IsZero() && !d.current.Ref().IsZero() {
		target = d.current.Ref()
	}
	if target.IsZero() {
		return studioPreviewResult{emptyText: "Select a definition to preview."}
	}
	rec, err := d.sandbox.Load(target)
	if err != nil {
		return studioPreviewResult{notice: err.Error(), noticeTone: "error", emptyText: err.Error()}
	}
	switch target.Kind {
	case "verb":
		return d.buildVerbPreview(rec)
	case "binding":
		return d.buildBindingPreview(p, rec, size)
	case "noun":
		return d.buildNounPreview(p, rec)
	case "page", "view", "view.scope", "template":
		if isCanvasEditableKind(rec.Kind()) && d.isVisualCanvasEnabled(p) {
			d.ensureCanvasFor(rec)
		}
		page, err := d.buildPageLikePreview(p, rec)
		if err != nil {
			if isCanvasEditableKind(rec.Kind()) && d.isVisualCanvasEnabled(p) && d.hasCanvas {
				return studioPreviewResult{notice: err.Error(), noticeTone: "warning"}
			}
			return studioPreviewResult{notice: err.Error(), noticeTone: "error", emptyText: err.Error()}
		}
		return studioPreviewResult{samplePage: page}
	default:
		cfg := values.PageConfig{
			ID: "studio-record-preview", Title: rec.Title(),
			Regions: []values.RegionConfig{{
				ID: "show", Title: rec.Title(), Kind: values.RegionDetail, ViewKey: "show",
				Source: values.SourceConfig{From: values.SourceRecord},
			}},
		}
		ref := rec.Ref()
		page, err := p.previewReader(d.source, d.sandbox, cfg, values.Route{View: cfg.ID, Ref: &ref})
		if err != nil {
			return studioPreviewResult{notice: err.Error(), noticeTone: "error", emptyText: err.Error()}
		}
		return studioPreviewResult{samplePage: page}
	}
}

func (d *designer) buildPageLikePreview(p *Prototype, rec values.Record) (values.Page, error) {
	var previewMode string
	var regionSpec values.Map
	for _, t := range d.tabs {
		if t.Kind == rec.Kind() {
			previewMode, regionSpec = t.Preview, t.Region
			break
		}
	}
	if previewMode == "" {
		switch rec.Kind() {
		case "page":
			previewMode = "page"
		case "view":
			previewMode, regionSpec = "viewRef", values.Map{"id": "sample", "kind": "list", "scopeRef": "tasks"}
		case "view.scope":
			previewMode, regionSpec = "scopeRef", values.Map{"id": "sample", "kind": "list", "viewKey": "table"}
		case "template":
			previewMode, regionSpec = "templateRef", values.Map{"id": "sample", "kind": "list", "scopeRef": "tasks"}
		}
	}

	var cfg values.PageConfig
	var err error
	if previewMode == "page" {
		cfg, err = values.DecodePageConfig(rec)
		if err == nil {
			d.bindPreviewSampleForPrimitives(&cfg)
		}
	} else {
		spec := values.CopyJSONMap(regionSpec)
		if spec == nil {
			return values.Page{}, fmt.Errorf("%s needs a sample region", rec.Kind())
		}
		spec[previewMode] = rec.Ref().ID
		raw, e := json.Marshal(spec)
		if e != nil {
			return values.Page{}, e
		}
		cfg = values.PageConfig{ID: rec.Ref().ID, Title: rec.Title(), Regions: make([]values.RegionConfig, 1)}
		err = json.Unmarshal(raw, &cfg.Regions[0])
	}
	if err != nil {
		return values.Page{}, err
	}
	return p.previewReader(d.source, d.sandbox, cfg, values.Route{View: cfg.ID, Ref: d.subject})
}

func (d *designer) bindPreviewSampleForPrimitives(cfg *values.PageConfig) {
	if cfg == nil {
		return
	}
	hasTasks := false
	checkedTasks := false
	for i := range cfg.Regions {
		rc := &cfg.Regions[i]
		if !values.IsContentViewKey(rc.ViewKey) || rc.Source.From != "" || rc.ScopeRef != "" || rc.Follows != "" {
			continue
		}
		if d.subject != nil && !d.subject.IsZero() {
			rc.Source = values.SourceConfig{From: values.SourceRecord}
			continue
		}
		if !checkedTasks {
			checkedTasks = true
			if set, err := d.sandbox.Query(values.QuerySpec{Kind: "task", Limit: 1}); err == nil && set.Len() > 0 {
				hasTasks = true
			}
		}
		if hasTasks {
			rc.Source = values.SourceConfig{From: values.SourceQuery, Kind: "task"}
		}
	}
}

// --- Binding Preview (Dispatch + Conflicts + Live Key Probe) ---

func (d *designer) buildBindingPreview(p *Prototype, rec values.Record, size values.Size) studioPreviewResult {
	rule, err := as[values.BindingRule](rec)
	if err != nil {
		return studioPreviewResult{notice: err.Error(), noticeTone: "error"}
	}
	ruleID := catalog.RuleID(rule)
	sev, sevLabel := d.sandbox.BindingConflictSeverity(rec.Ref())

	var badges []studioPreviewBadge
	if sevLabel != "" {
		tone := "warning"
		if sev == "reserved" || sev == "collision" || sev == "error" {
			tone = "error"
		} else if sev == "unbound" {
			tone = "muted"
		}
		badges = append(badges, studioPreviewBadge{Text: sevLabel, Tone: tone})
	}
	if rule.Capture {
		badges = append(badges, studioPreviewBadge{Text: "capture", Tone: "accent"})
	}
	if rule.AwaitChar {
		badges = append(badges, studioPreviewBadge{Text: "awaitChar", Tone: "info"})
	}

	trigger := strings.Join(rule.Keys, " ")
	if rule.KeysFrom != "" {
		trigger = "from:" + rule.KeysFrom
	} else if rule.Class != "" {
		trigger = "class:" + rule.Class
	}
	scope := cmp.Or(rule.NounKind, "*")
	if rule.Mode != "" {
		scope += " / " + rule.Mode
	}
	summaryRows := []studioPreviewRow{
		{Badge: "trigger", Tone: "accent", Label: cmp.Or(trigger, "(none)"), Detail: scope},
		{Badge: "verb", Tone: "info", Label: cmp.Or(rule.Verb, "(unbound)"), Detail: formatCompactArgs(rule.Args)},
	}
	if rule.Hint != "" {
		summaryRows = append(summaryRows, studioPreviewRow{Badge: "hint", Tone: "muted", Label: rule.Hint})
	}
	if len(rule.ExceptModes) > 0 {
		summaryRows = append(summaryRows, studioPreviewRow{Badge: "except", Tone: "muted", Label: strings.Join(rule.ExceptModes, ", ")})
	}
	guardVerdict := evaluateBindingGuardsSummary(rule, layeredSettings{first: p.hostSettings, then: config.SettingsIn(d.sandbox)})
	if rule.When != "" || rule.IfSetting != "" {
		gTone := "info"
		if strings.Contains(guardVerdict, "invalid") || strings.Contains(guardVerdict, "disabled") {
			gTone = "warning"
		}
		summaryRows = append(summaryRows, studioPreviewRow{Badge: "guards", Tone: gTone, Label: guardVerdict})
	}
	dispatchCard := studioPreviewSection{
		ID: "binding-dispatch", Title: fmt.Sprintf("%s -> %s", cmp.Or(trigger, ruleID), cmp.Or(rule.Verb, "unbound")),
		Badges: badges, Rows: summaryRows,
	}

	conflicts := collectRuleConflicts(d.sandbox.ConflictMap(), ruleID, rec.Ref().ID)
	var conflictRows []studioPreviewRow
	conflictTone := "success"
	if len(conflicts) == 0 {
		conflictRows = []studioPreviewRow{{Badge: "✓", Tone: "success", Label: "No competing or shadowing rules"}}
	} else {
		conflictTone = "warning"
		for _, c := range conflicts {
			cSev, cLbl := conflictSeverityAndLabel([]catalog.BindingConflict{c})
			rowTone := "warning"
			if cSev == "reserved" || cSev == "collision" || cSev == "error" {
				rowTone, conflictTone = "error", "error"
			} else if cSev == "unbound" {
				rowTone = "muted"
			}
			conflictRows = append(conflictRows, studioPreviewRow{
				Badge: cLbl, Tone: rowTone, Label: cmp.Or(c.PeerRuleID, c.Verb, c.RuleID), Detail: c.Summary,
			})
		}
	}
	conflictCard := studioPreviewSection{
		ID: "binding-conflicts", Title: "Competing & Shadowing Rules", Tone: conflictTone, Rows: conflictRows,
	}

	var probeRows []studioPreviewRow
	if d.lastProbe != nil {
		probeRows = append(probeRows, studioPreviewRow{
			Badge: "probe " + d.lastProbe.keys, Tone: "accent", Label: d.lastProbe.summary, Detail: d.lastProbe.guardVerdict,
		})
	} else if len(rule.Keys) > 0 {
		keys := slices.Clone(rule.Keys)
		if rule.AwaitChar {
			keys = append(keys, "a")
		}
		auto := d.runProbe(p, size, keys)
		probeRows = append(probeRows, studioPreviewRow{
			Badge: strings.Join(keys, " "), Tone: "info", Label: auto.summary, Detail: guardVerdict,
		})
	}
	probeCard := studioPreviewSection{
		ID: "binding-probe", Title: "Live Key Probe", Tone: "info", Rows: probeRows,
		Empty: "Run designer.probe with a key sequence to test live dispatch.",
	}
	return studioPreviewResult{sections: []studioPreviewSection{dispatchCard, conflictCard, probeCard}}
}

func collectRuleConflicts(cmap map[string][]catalog.BindingConflict, ruleID, refID string) []catalog.BindingConflict {
	var out []catalog.BindingConflict
	seen := map[string]bool{}
	add := func(c catalog.BindingConflict) {
		k := fmt.Sprintf("%s|%s|%s|%s", c.Kind, c.RuleID, c.PeerRuleID, c.Summary)
		if !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	for _, c := range cmap[ruleID] {
		add(c)
	}
	if refID != "" && refID != ruleID {
		for _, c := range cmap[refID] {
			add(c)
		}
	}
	for _, list := range cmap {
		for _, c := range list {
			if c.PeerRuleID == ruleID || (refID != "" && c.PeerRuleID == refID) {
				add(c)
			}
		}
	}
	return out
}

func evaluateBindingGuardsSummary(rule values.BindingRule, settings values.SettingsReader) string {
	var parts []string
	if rule.IfSetting != "" {
		key, inv := strings.CutPrefix(rule.IfSetting, "!")
		enabled := settings == nil || settings.Bool(key, true)
		state := "disabled"
		if enabled != inv {
			state = "enabled"
		}
		parts = append(parts, fmt.Sprintf("ifSetting %s: %s", rule.IfSetting, state))
	}
	if rule.When != "" {
		if _, err := catalog.New().Writer().Bind(values.BindingRule{NounKind: "*", Keys: []string{"f12"}, When: rule.When}); err != nil {
			parts = append(parts, fmt.Sprintf("when %q: invalid (%v)", rule.When, err))
		} else {
			parts = append(parts, fmt.Sprintf("when %q: valid", rule.When))
		}
	}
	if len(parts) == 0 {
		return "no guards"
	}
	return strings.Join(parts, " · ")
}

func (d *designer) runProbe(p *Prototype, size values.Size, keys []string) studioProbeResult {
	if size.Width <= 0 || size.Height <= 0 {
		size = values.Size{Width: 100, Height: 30}
	}
	before, after := d.sandbox.bindings()
	keyStr := strings.Join(keys, " ")
	if frame, ok := p.frames.Frame(d.frame); ok {
		original, rebound, err := p.ProbeFrame(frame, before, after, keys)
		if err != nil {
			return studioProbeResult{keys: keyStr, summary: err.Error()}
		}
		return studioProbeResult{
			keys: keyStr, original: original.String(), rebound: rebound.String(),
			summary: fmt.Sprintf("original %s · rebound %s", original, rebound), hasComparison: true,
		}
	}
	targetPage := d.sample
	if targetPage.ID() == "" {
		targetPage = values.NewPage(values.PageSpec{
			ID: "probe-sample", Title: "Sample", Reader: d.sandbox,
			Settings: layeredSettings{first: p.hostSettings, then: config.SettingsIn(d.sandbox)},
		})
	}
	screen := values.NewScreen(targetPage, "", size)
	origProbe := p.probeKeys(d.source.catalog, screen, keys)
	fork, err := d.sandbox.ForkCatalog(d.source.catalog)
	if err != nil {
		return studioProbeResult{keys: keyStr, summary: err.Error()}
	}
	reboundProbe := p.probeKeys(fork, screen, keys)
	return studioProbeResult{
		keys: keyStr, original: origProbe.String(), rebound: reboundProbe.String(),
		summary: reboundProbe.String(), hasComparison: len(before) > 0 || len(after) > 0,
	}
}

// --- Noun / Schema Live Table + Show Preview ---

type nounSampleOverlay struct {
	*studioSandbox
	kind    string
	samples []values.Record
}

func (o *nounSampleOverlay) Load(ref values.Ref) (values.Record, error) {
	for _, rec := range o.samples {
		if rec.Ref() == ref {
			return rec.WithReader(o), nil
		}
	}
	return o.studioSandbox.Load(ref)
}

func (o *nounSampleOverlay) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Kind == o.kind {
		rows := make([]values.Record, len(o.samples))
		for i, rec := range o.samples {
			rows[i] = rec.WithReader(o)
		}
		return spec.SelectRecords(rows, o), nil
	}
	return o.studioSandbox.Query(spec)
}

func (d *designer) buildNounPreview(p *Prototype, rec values.Record) studioPreviewResult {
	kind := cmp.Or(values.Args(rec.Raw()).String("kind", ""), rec.Ref().ID)
	if kind == "" {
		return studioPreviewResult{emptyText: "Noun needs a kind to preview."}
	}
	schema, _ := d.sandbox.Schema(kind)
	if schema.Kind == "" {
		schema = synthesizeSchemaFromNoun(rec, values.Schema{Kind: kind}, false)
	}
	var reader values.GraphReader = d.sandbox
	if existing, err := d.sandbox.Query(values.QuerySpec{Kind: kind, Limit: 20}); err != nil || existing.Len() == 0 {
		reader = &nounSampleOverlay{
			studioSandbox: d.sandbox, kind: kind,
			samples: synthesizeSampleRecords(schema, d.sandbox, 2),
		}
	}
	cfg := values.PageConfig{
		ID: "noun-preview-" + kind, Title: cmp.Or(schema.Plural, schema.Title, kind), Layout: "stack",
		Regions: []values.RegionConfig{
			{
				ID: "table", Title: cmp.Or(schema.Plural, kind), Kind: values.RegionList,
				ViewKey: "table", Columns: pickNounPreviewColumns(schema),
				Source: values.SourceConfig{From: values.SourceQuery, Kind: kind},
			},
			{
				ID: "show", Title: cmp.Or(schema.Title, kind) + " Details", Kind: values.RegionDetail,
				ViewKey: "show", Follows: "table",
			},
		},
	}
	page, err := p.previewReader(d.source, reader, cfg, values.Route{View: cfg.ID, SetSpec: &values.QuerySpec{Kind: kind}})
	if err != nil {
		return studioPreviewResult{notice: err.Error(), noticeTone: "error", emptyText: err.Error()}
	}
	return studioPreviewResult{samplePage: page}
}

func pickNounPreviewColumns(schema values.Schema) []string {
	if len(schema.DefaultColumns) > 0 {
		return slices.Clone(schema.DefaultColumns)
	}
	var cols []string
	for _, f := range schema.Fields {
		if strings.HasPrefix(f.Name, "*.") || f.Name == "createdAt" || f.Name == "updatedAt" {
			continue
		}
		cols = append(cols, f.Name)
		if len(cols) >= 4 {
			break
		}
	}
	if len(cols) == 0 {
		return []string{"id", "title"}
	}
	return cols
}

func synthesizeSampleRecords(schema values.Schema, reader values.GraphReader, count int) []values.Record {
	title := cmp.Or(schema.Title, schema.Kind, "Item")
	out := make([]values.Record, 0, count)
	for i := range count {
		n := i + 1
		id := fmt.Sprintf("sample-%s-%d", schema.Kind, n)
		raw := values.Map{
			"id": id, "recordKind": schema.Kind,
			"title": fmt.Sprintf("Sample %s %d", title, n), "archiveStatus": "active",
		}
		for _, f := range schema.Fields {
			if f.Name == "" || strings.HasPrefix(f.Name, "*.") || f.Name == "id" || f.Name == "recordKind" {
				continue
			}
			if _, already := raw[f.Name]; already && f.Name != "title" {
				continue
			}
			switch f.Kind {
			case values.FieldChoice:
				if len(f.Choices) > 0 {
					raw[f.Name] = f.Choices[i%len(f.Choices)].Value
				} else {
					raw[f.Name] = fmt.Sprintf("choice-%d", n)
				}
			case values.FieldMulti:
				if len(f.Choices) > 0 {
					raw[f.Name] = []string{f.Choices[i%len(f.Choices)].Value}
				} else {
					raw[f.Name] = []string{fmt.Sprintf("item-%d", n)}
				}
			case values.FieldBool:
				raw[f.Name] = i%2 == 0
			case values.FieldNumber:
				raw[f.Name] = n * 10
			case values.FieldList:
				raw[f.Name] = []string{fmt.Sprintf("%s-%d", f.Name, n)}
			case values.FieldObject:
				raw[f.Name] = values.Map{"key": fmt.Sprintf("val-%d", n)}
			case values.FieldRef:
				if f.RefKind != "" {
					raw[f.Name] = values.Ref{Kind: f.RefKind, ID: fmt.Sprintf("sample-%d", n)}
				}
			default:
				if f.Name == "title" {
					raw[f.Name] = fmt.Sprintf("Sample %s %d", title, n)
				} else if f.Name == "description" {
					raw[f.Name] = fmt.Sprintf("Synthetic preview record %d for %s", n, title)
				} else {
					raw[f.Name] = fmt.Sprintf("%s %d", cmp.Or(f.Label, f.Name), n)
				}
			}
		}
		out = append(out, values.NewRecord(values.Ref{Kind: schema.Kind, ID: id}, schema, raw, reader, nil))
	}
	return out
}

func formatCompactArgs(args values.Args) string {
	if len(args) == 0 {
		return ""
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, args[k]))
	}
	return strings.Join(parts, " ")
}

// buildStudioPreviewParams produces the ViewParams contract consumed by ui.buildStudioPreview.
func (d *designer) buildStudioPreviewParams(p *Prototype, res studioPreviewResult, theme string, size values.Size) values.Map {
	params := values.Map{
		"dirtyCount": d.sandbox.DirtyCount(), "frame": int(d.frame), "pinned": d.pinned,
		"scroll": d.previewScroll, "previewNode": nil, "sections": nil, "samplePage": nil,
		"markdown": "", "emptyText": cmp.Or(res.emptyText, "Select a definition to preview."),
	}
	if d.pinned && !d.preview.IsZero() {
		params["pinnedTitle"] = d.preview.String()
	}
	if d.subject != nil && !d.subject.IsZero() {
		label := d.subject.String()
		if rec, err := d.sandbox.Load(*d.subject); err == nil && rec.Title() != "" {
			label = rec.Title()
		}
		params["subject"] = label
	}
	if notice := cmp.Or(d.notice, res.notice); notice != "" {
		params["notice"] = notice
		params["noticeTone"] = cmp.Or(d.noticeTone, res.noticeTone, "info")
	}
	applied, total := d.sandbox.HistoryPos()
	dirtyCount := d.sandbox.DirtyCount()
	if dirtyCount > 0 {
		params["dirtyLabel"] = fmt.Sprintf("%d staged · Sandbox %d/%d", dirtyCount, applied, total)
	} else {
		params["dirtyLabel"] = fmt.Sprintf("Sandbox %d/%d", applied, total)
		params["dirtyTone"] = "muted"
	}
	if !d.current.Ref().IsZero() {
		if orig, ok := d.sandbox.OriginOfCopy(d.current.Ref()); ok {
			params["ribbonBadges"] = []studioPreviewBadge{{Text: "Copy of " + orig.String(), Tone: "accent"}}
		}
	}
	params["width"] = max(40, size.Width/2)
	params["maxHintRows"] = 3
	var sampleNode map[string]any
	if res.samplePage.ID() != "" {
		if node, ok := p.projectSampleNode(res.samplePage, theme, size); ok {
			sampleNode = node
		}
	}
	targetKind := d.preview.Kind
	if targetKind == "" {
		targetKind = d.current.Kind()
	}
	if isCanvasEditableKind(targetKind) && d.isVisualCanvasEnabled(p) && d.hasCanvas {
		availW := max(40, size.Width/2)
		if canvasNode, ok := projectCanvasNodeMap(d.canvas, availW); ok {
			params["canvas"] = d.canvas
			params["canvasSplitting"] = d.canvas.InSplitPreview()
			mode := "unified"
			if p != nil && p.config != nil {
				if v := strings.ToLower(strings.TrimSpace(p.config.Settings().String("designer.canvasPreviewMode", "unified"))); v != "" {
					mode = v
				}
			}
			if d.canvasWireframe {
				if mode == "wireframe" {
					mode = "unified"
				} else {
					mode = "wireframe"
				}
			}
			params["canvasWireframe"] = mode == "wireframe"
			switch mode {
			case "wireframe":
				params["previewNode"] = canvasNode
			case "stacked":
				if sampleNode != nil && len(res.samplePage.Regions()) > 0 {
					canvasFlex := 1
					if d.canvas.InSplitPreview() {
						canvasFlex = 2
					}
					canvasNode["box"] = map[string]any{"flex": canvasFlex}
					sampleNode["box"] = map[string]any{"flex": 1}
					params["previewNode"] = map[string]any{
						"id":       "studio-preview/canvas-and-sample",
						"kind":     "vstack",
						"gap":      1,
						"box":      map[string]any{"flex": 1},
						"children": []any{canvasNode, sampleNode},
					}
				} else {
					params["previewNode"] = canvasNode
				}
			default: // "unified": embed live rendered regions directly inside editable canvas boxes
				if sampleNode != nil && len(res.samplePage.Regions()) > 0 {
					params["previewNode"] = embedSampleRegionsIntoCanvas(canvasNode, sampleNode)
				} else {
					params["previewNode"] = canvasNode
				}
			}
		} else if sampleNode != nil {
			params["previewNode"] = sampleNode
		}
	} else if sampleNode != nil {
		params["previewNode"] = sampleNode
	} else if len(res.sections) > 0 {
		params["sections"] = res.sections
	}
	params["hints"] = d.studioHints()
	return params
}

func (d *designer) studioHints() []values.Hint {
	if d.source.catalog == nil {
		return nil
	}
	mode := "studio"
	if d.panel == "canvas" || (d.hasCanvas && d.canvas.InSplitPreview()) {
		mode = "studio-canvas"
	}
	var out []values.Hint
	for _, rule := range d.source.catalog.Reader().ForNoun("region").Bindings(mode) {
		if rule.Mode == mode && len(rule.Keys) > 0 && rule.Hint != "" {
			if rule.Verb == "region.selectInnerTab" {
				continue
			}
			out = append(out, values.Hint{Key: strings.Join(rule.Keys, " "), Label: rule.Hint})
		}
	}
	if len(out) == 0 && mode != "designer" {
		for _, rule := range d.source.catalog.Reader().ForNoun("region").Bindings("designer") {
			if rule.Mode == "designer" && len(rule.Keys) > 0 && rule.Hint != "" {
				out = append(out, values.Hint{Key: strings.Join(rule.Keys, " "), Label: rule.Hint})
			}
		}
	}
	return out
}

func renderSectionsMarkdown(sections []studioPreviewSection, notice string) string {
	var out strings.Builder
	if notice != "" {
		out.WriteString(notice)
		out.WriteString("\n\n")
	}
	for _, sec := range sections {
		if sec.Title != "" {
			fmt.Fprintf(&out, "### %s\n", sec.Title)
		}
		if sec.Subtitle != "" {
			fmt.Fprintf(&out, "_%s_\n", sec.Subtitle)
		}
		if len(sec.Rows) == 0 && sec.Empty != "" {
			fmt.Fprintf(&out, "- %s\n", sec.Empty)
		}
		for _, row := range sec.Rows {
			var parts []string
			if row.Badge != "" {
				parts = append(parts, "["+row.Badge+"]")
			}
			if row.Label != "" {
				parts = append(parts, row.Label)
			}
			if row.Detail != "" {
				parts = append(parts, row.Detail)
			}
			if row.Meta != "" {
				parts = append(parts, "("+row.Meta+")")
			}
			fmt.Fprintf(&out, "- %s\n", strings.Join(parts, " "))
		}
		out.WriteByte('\n')
	}
	return strings.TrimSpace(out.String())
}
