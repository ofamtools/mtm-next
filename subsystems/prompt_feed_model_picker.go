package subsystems

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	promptFeedModelDefaultID        = "__default__"
	promptFeedHarnessDefaultModelID = "__harness_default__"
	promptFeedSettingDefaultID      = "__setting_default__"
	promptFeedApplyDefaultsID       = "__apply_defaults__"
)

type modelPickerHarness struct {
	id           string
	label        string
	defaultModel string
	record       *values.Record
}

func (p *Prototype) projectPromptFeedActivePanes(route values.Route, _ values.Record) (values.RecordSet, error) {
	panes, err := p.promptFeedService().ActivePanes()
	if err != nil {
		return values.RecordSet{}, err
	}
	seen := make(map[string]bool, len(panes))
	for _, rec := range panes {
		seen[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rec.Ref().ID), data.KindPane+":"))] = true
	}
	for _, rawID := range values.Args(route.Params).Strings("panes") {
		id := strings.TrimPrefix(strings.TrimSpace(rawID), data.KindPane+":")
		if id == "" {
			continue
		}
		norm := strings.ToLower(id)
		if seen[norm] {
			continue
		}
		seen[norm] = true
		var rec values.Record
		if p.reader != nil {
			if loaded, lerr := p.reader.Load(values.Ref{Kind: data.KindPane, ID: id}); lerr == nil && !loaded.Ref().IsZero() {
				rec = loaded
			}
		}
		if rec.Ref().IsZero() {
			rec = values.NewRecord(
				values.Ref{Kind: data.KindPane, ID: id},
				values.Schema{},
				values.Map{"id": id, "title": p.promptFeedPaneLabel(id)},
				nil,
				nil,
			)
		} else if strings.TrimSpace(rec.Field("title").DisplayText()) == "" {
			raw := rec.Raw()
			raw["title"] = p.promptFeedPaneLabel(id)
			rec = rec.WithProperties(raw)
		}
		panes = append(panes, rec)
	}
	return values.NewRecordSet(panes, p.reader), nil
}

func (p *Prototype) projectPromptFeedTargetPanes(_ values.Route, _ values.Record) (values.RecordSet, error) {
	active, err := p.promptFeedService().ActivePanes()
	if err != nil {
		return values.RecordSet{}, err
	}
	out := make([]values.Record, 0, len(active))
	seen := make(map[string]bool, len(active))
	for _, rec := range active {
		out = append(out, rec)
		seen[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rec.Ref().ID), data.KindPane+":"))] = true
	}
	if p.reader != nil {
		if all, qerr := p.reader.Query(values.QuerySpec{Kind: data.KindPane, SortBy: "updatedAt", Desc: true}); qerr == nil {
			for _, rec := range all.Items() {
				if strings.EqualFold(strings.TrimSpace(rec.Field("archiveStatus").DisplayText()), "archived") {
					continue
				}
				norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rec.Ref().ID), data.KindPane+":"))
				if norm == "" || seen[norm] {
					continue
				}
				seen[norm] = true
				out = append(out, rec)
			}
		}
	}
	return values.NewRecordSet(out, p.reader), nil
}

func autoIncludeSubmittedPane(route values.Route, paneID string) (values.Route, bool) {
	id := strings.TrimPrefix(strings.TrimSpace(paneID), data.KindPane+":")
	if id == "" {
		return route, false
	}
	selected := values.Args(route.Params).Strings("panes")
	if len(selected) == 0 {
		return route, false
	}
	normID := strings.ToLower(id)
	for _, existing := range selected {
		normExisting := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(existing), data.KindPane+":"))
		if normExisting == normID {
			return route, false
		}
	}
	updated := route
	updated.Params = maps.Clone(route.Params)
	if updated.Params == nil {
		updated.Params = values.Map{}
	}
	nextPanes := make([]string, 0, len(selected)+1)
	nextPanes = append(nextPanes, selected...)
	nextPanes = append(nextPanes, id)
	updated.Params["panes"] = nextPanes
	return updated, true
}

func (p *Prototype) stepPromptFeedPickModel(rs values.RunState, _ values.Args) values.RunState {
	harnesses := p.promptFeedPickerHarnesses()
	byID := make(map[string]modelPickerHarness, len(harnesses))
	rows := make([]values.Record, 0, len(harnesses)+1)
	rows = append(rows, values.NewRecord(
		values.Ref{Kind: "prompt.model_choice", ID: promptFeedModelDefaultID},
		values.Schema{},
		values.Map{
			"id":          promptFeedModelDefaultID,
			"title":       "Default (auto)",
			"description": "Clear harness, model, and model settings",
		},
		nil,
		nil,
	))
	for _, h := range harnesses {
		byID[h.id] = h
		desc := ""
		if !strings.EqualFold(h.label, h.id) {
			desc = h.id
		}
		rows = append(rows, values.NewRecord(
			values.Ref{Kind: "harness", ID: h.id},
			values.Schema{},
			values.Map{
				"id":          h.id,
				"title":       h.label,
				"description": desc,
			},
			nil,
			nil,
		))
	}

	level1 := values.NestedLevel{
		Crumb: "Model · Harness",
		Route: values.Route{
			View: "modal.picker",
			Params: values.Map{
				"title": "Model · Choose Harness",
				"items": values.NewRecordSet(rows, nil),
			},
		},
		HasChildren: func(rec values.Record) bool {
			return rec.Ref().ID != promptFeedModelDefaultID
		},
		Children: func(rec values.Record) (values.NestedLevel, error) {
			h, ok := byID[rec.Ref().ID]
			if !ok {
				h = modelPickerHarness{id: rec.Ref().ID, label: cmp.Or(rec.Title(), rec.Ref().ID)}
			}
			return p.promptFeedModelLevel(h), nil
		},
		Choose: func(state values.RunState, rec values.Record) values.RunState {
			if rec.Ref().ID == promptFeedModelDefaultID {
				return p.applyPromptFeedModelSelection(state, "", "", "", nil)
			}
			return state
		},
	}
	return rs.OpenNested(p.UI(), level1)
}

func (p *Prototype) promptFeedModelLevel(h modelPickerHarness) values.NestedLevel {
	models := p.promptFeedModelsForHarness(h)
	allowedByID := make(map[string][]harness.ConfigurableSetting, len(models)+1)
	modelLabels := make(map[string]string, len(models)+1)

	defaultSettings := p.allowedModelSettings(h.record, h.id, nil, false)
	allowedByID[promptFeedHarnessDefaultModelID] = defaultSettings
	modelLabels[promptFeedHarnessDefaultModelID] = "Default"

	rows := make([]values.Record, 0, len(models)+1)
	defaultDesc := "Let " + h.label + " choose its default model"
	if h.defaultModel != "" {
		defaultDesc = "Default model (" + strings.TrimPrefix(h.defaultModel, "model:") + ")"
	}
	rows = append(rows, values.NewRecord(
		values.Ref{Kind: "prompt.model_choice", ID: promptFeedHarnessDefaultModelID},
		values.Schema{},
		values.Map{
			"id":          promptFeedHarnessDefaultModelID,
			"title":       "Use harness default",
			"description": defaultDesc,
		},
		nil,
		nil,
	))

	for _, m := range models {
		modelRec := m
		id := modelRec.Ref().ID
		label := cmp.Or(strings.TrimSpace(modelRec.Field("name").DisplayText()), strings.TrimSpace(modelRec.HumanTitle()), id)
		allowed := p.allowedModelSettings(h.record, h.id, &modelRec, true)
		allowedByID[id] = allowed
		modelLabels[id] = label
		rows = append(rows, values.NewRecord(
			values.Ref{Kind: "model", ID: id},
			values.Schema{},
			values.Map{
				"id":          id,
				"title":       label,
				"description": summarizeAllowedSettings(allowed),
			},
			nil,
			nil,
		))
	}

	return values.NestedLevel{
		Crumb: h.label,
		Route: values.Route{
			View: "modal.picker",
			Params: values.Map{
				"title": "Model › " + h.label,
				"items": values.NewRecordSet(rows, nil),
			},
		},
		HasChildren: func(rec values.Record) bool {
			return len(allowedByID[rec.Ref().ID]) > 0
		},
		Children: func(rec values.Record) (values.NestedLevel, error) {
			rowID := rec.Ref().ID
			modelID := rowID
			if modelID == promptFeedHarnessDefaultModelID {
				modelID = ""
			}
			modelLabel := cmp.Or(modelLabels[rowID], rec.Title(), rowID)
			return p.promptFeedSettingsLevel(h, modelID, modelLabel, allowedByID[rowID]), nil
		},
		Choose: func(state values.RunState, rec values.Record) values.RunState {
			modelID := rec.Ref().ID
			if modelID == promptFeedHarnessDefaultModelID {
				modelID = ""
			}
			return p.applyPromptFeedModelSelection(state, h.id, modelID, "", nil)
		},
	}
}

func (p *Prototype) promptFeedSettingsLevel(h modelPickerHarness, modelID, modelLabel string, allowed []harness.ConfigurableSetting) values.NestedLevel {
	if len(allowed) == 1 {
		return p.promptFeedSingleSettingLevel(h, modelID, modelLabel, allowed[0])
	}

	byKey := make(map[string]harness.ConfigurableSetting, len(allowed))
	rows := make([]values.Record, 0, len(allowed)+1)
	rows = append(rows, values.NewRecord(
		values.Ref{Kind: "prompt.model_setting", ID: promptFeedApplyDefaultsID},
		values.Schema{},
		values.Map{
			"id":          promptFeedApplyDefaultsID,
			"title":       "✓ Apply defaults",
			"description": "Use default settings for " + modelLabel,
		},
		nil,
		nil,
	))
	for _, setting := range allowed {
		byKey[setting.Key] = setting
		label := cmp.Or(strings.TrimSpace(setting.Label), setting.Key)
		rows = append(rows, values.NewRecord(
			values.Ref{Kind: "prompt.model_setting", ID: setting.Key},
			values.Schema{},
			values.Map{
				"id":          setting.Key,
				"title":       label,
				"description": strings.Join(setting.Options, ", "),
			},
			nil,
			nil,
		))
	}

	return values.NestedLevel{
		Crumb: modelLabel,
		Route: values.Route{
			View: "modal.picker",
			Params: values.Map{
				"title": "Model › " + h.label + " › " + modelLabel,
				"items": values.NewRecordSet(rows, nil),
			},
		},
		HasChildren: func(rec values.Record) bool {
			return rec.Ref().ID != promptFeedApplyDefaultsID
		},
		Children: func(rec values.Record) (values.NestedLevel, error) {
			setting := byKey[rec.Ref().ID]
			return p.promptFeedSingleSettingLevel(h, modelID, modelLabel, setting), nil
		},
		Choose: func(state values.RunState, rec values.Record) values.RunState {
			if rec.Ref().ID == promptFeedApplyDefaultsID {
				return p.applyPromptFeedModelSelection(state, h.id, modelID, "", nil)
			}
			return state
		},
	}
}

func (p *Prototype) promptFeedSingleSettingLevel(h modelPickerHarness, modelID, modelLabel string, setting harness.ConfigurableSetting) values.NestedLevel {
	label := cmp.Or(strings.TrimSpace(setting.Label), setting.Key)
	rows := make([]values.Record, 0, len(setting.Options)+1)
	rows = append(rows, values.NewRecord(
		values.Ref{Kind: "prompt.model_setting_option", ID: promptFeedSettingDefaultID},
		values.Schema{},
		values.Map{
			"id":          promptFeedSettingDefaultID,
			"title":       "Default (harness default)",
			"description": "Use " + h.label + " default for " + label,
			"value":       "",
		},
		nil,
		nil,
	))
	for _, opt := range setting.Options {
		rows = append(rows, values.NewRecord(
			values.Ref{Kind: "prompt.model_setting_option", ID: opt},
			values.Schema{},
			values.Map{
				"id":          opt,
				"title":       label + ": " + opt,
				"description": h.label + " · " + modelLabel,
				"value":       opt,
			},
			nil,
			nil,
		))
	}

	return values.NestedLevel{
		Crumb: modelLabel,
		Route: values.Route{
			View: "modal.picker",
			Params: values.Map{
				"title": "Model › " + h.label + " › " + modelLabel,
				"items": values.NewRecordSet(rows, nil),
			},
		},
		Choose: func(state values.RunState, rec values.Record) values.RunState {
			val := strings.TrimSpace(rec.Field("value").DisplayText())
			if strings.EqualFold(setting.Key, "reasoningLevel") {
				return p.applyPromptFeedModelSelection(state, h.id, modelID, val, nil)
			}
			var extra map[string]string
			if val != "" {
				extra = map[string]string{setting.Key: val}
			}
			return p.applyPromptFeedModelSelection(state, h.id, modelID, "", extra)
		},
	}
}

func (p *Prototype) applyPromptFeedModelSelection(rs values.RunState, harnessID, modelID, reasoningLevel string, extraSettings map[string]string) values.RunState {
	screen := rs.Screen()
	if screen.Top().Z() > 0 && screen.Top().Page().Route().View == "modal.picker" {
		screen = screen.Pop()
	}
	rs = rs.WithScreen(screen)
	page, region := screen.Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}

	route := clonePromptFeedRoute(page)
	route.Params["harness"] = strings.TrimSpace(harnessID)
	route.Params["model"] = strings.TrimSpace(modelID)
	route.Params["reasoningLevel"] = strings.TrimSpace(reasoningLevel)
	settingsMap := values.Map{}
	for k, v := range extraSettings {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			settingsMap[k] = v
		}
	}
	route.Params["modelSettings"] = settingsMap

	nextScreen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "")
	if err != nil {
		return rs.Fail(err)
	}
	msg := "Model: default"
	var parts []string
	if harnessID != "" {
		parts = append(parts, p.promptFeedEntityLabel("harness", harnessID, ""))
	}
	if modelID != "" {
		parts = append(parts, p.promptFeedEntityLabel("model", modelID, ""))
	}
	if reasoningLevel != "" {
		parts = append(parts, reasoningLevel)
	}
	for _, k := range slices.Sorted(maps.Keys(extraSettings)) {
		if v := strings.TrimSpace(extraSettings[k]); v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	if len(parts) > 0 {
		msg = "Model: " + strings.Join(parts, " / ")
	}
	return notify(rs.WithScreen(nextScreen), msg, "info")
}

func (p *Prototype) promptFeedPickerHarnesses() []modelPickerHarness {
	byID := map[string]modelPickerHarness{}
	excluded := map[string]bool{}

	if p.reader != nil {
		if set, err := p.reader.Query(values.QuerySpec{Kind: "harness"}); err == nil {
			for _, rec := range set.Items() {
				id := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rec.Ref().ID), "harness:"))
				if id == "" {
					continue
				}
				shell, _ := rec.Field("shell").AsBool()
				disabled, _ := rec.Field("disabled").AsBool()
				aliasOf := strings.TrimSpace(rec.Field("aliasOf").DisplayText())
				if shell || disabled || aliasOf != "" {
					excluded[id] = true
					continue
				}
				recCopy := rec
				label := cmp.Or(strings.TrimSpace(rec.Field("label").DisplayText()), strings.TrimSpace(rec.HumanTitle()), id)
				defaultModel := refOrTextID(rec, "defaultModel", "model")
				byID[id] = modelPickerHarness{
					id:           id,
					label:        label,
					defaultModel: defaultModel,
					record:       &recCopy,
				}
			}
		}
	}

	for rawID, def := range harness.DefaultConfigs() {
		id := strings.ToLower(strings.TrimSpace(rawID))
		if id == "" || def.Shell || def.Disabled || strings.TrimSpace(def.AliasOf) != "" || excluded[id] {
			continue
		}
		if existing, ok := byID[id]; ok {
			if existing.label == "" || strings.EqualFold(existing.label, id) {
				if def.Label != "" {
					existing.label = def.Label
				}
			}
			if existing.defaultModel == "" && def.DefaultModel != "" {
				existing.defaultModel = strings.TrimPrefix(strings.TrimSpace(def.DefaultModel), "model:")
			}
			byID[id] = existing
			continue
		}
		byID[id] = modelPickerHarness{
			id:           id,
			label:        cmp.Or(strings.TrimSpace(def.Label), id),
			defaultModel: strings.TrimPrefix(strings.TrimSpace(def.DefaultModel), "model:"),
		}
	}

	out := make([]modelPickerHarness, 0, len(byID))
	for _, h := range byID {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b modelPickerHarness) int {
		if c := cmp.Compare(strings.ToLower(a.label), strings.ToLower(b.label)); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	return out
}

func (p *Prototype) promptFeedModelsForHarness(h modelPickerHarness) []values.Record {
	if p.reader == nil {
		return nil
	}
	set, err := p.reader.Query(values.QuerySpec{Kind: "model"})
	if err != nil {
		return nil
	}
	var out []values.Record
	for _, rec := range set.Items() {
		if modelBelongsToHarness(rec, h.id, h.defaultModel) {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b values.Record) int {
		la := strings.ToLower(cmp.Or(strings.TrimSpace(a.Field("name").DisplayText()), strings.TrimSpace(a.HumanTitle()), a.Ref().ID))
		lb := strings.ToLower(cmp.Or(strings.TrimSpace(b.Field("name").DisplayText()), strings.TrimSpace(b.HumanTitle()), b.Ref().ID))
		if c := cmp.Compare(la, lb); c != 0 {
			return c
		}
		return cmp.Compare(a.Ref().ID, b.Ref().ID)
	})
	return out
}

func (p *Prototype) allowedModelSettings(harnessRec *values.Record, harnessID string, modelRec *values.Record, hasModel bool) []harness.ConfigurableSetting {
	harnessSettings := resolveHarnessConfigurableSettings(harnessRec, harnessID)
	if !hasModel || modelRec == nil {
		defaultModelID := ""
		if harnessRec != nil {
			defaultModelID = refOrTextID(*harnessRec, "defaultModel", "model")
		}
		if defaultModelID == "" {
			if entry, ok := harness.ResolveEntry(harnessID, harness.FileConfig{}); ok {
				defaultModelID = strings.TrimPrefix(strings.TrimSpace(entry.DefaultModel), "model:")
			}
		}
		if defaultModelID != "" && p.reader != nil {
			if defRec, err := p.reader.Load(values.Ref{Kind: "model", ID: defaultModelID}); err == nil && !defRec.Ref().IsZero() {
				return intersectModelSettings(harnessSettings, &defRec)
			}
		}
		return harnessSettings
	}
	return intersectModelSettings(harnessSettings, modelRec)
}

func resolveHarnessConfigurableSettings(harnessRec *values.Record, harnessID string) []harness.ConfigurableSetting {
	if harnessRec != nil {
		if raw, exists := harnessRec.Raw()["configurableSettings"]; exists && raw != nil {
			if parsed, ok := parseConfigurableSettings(raw); ok {
				return parsed
			}
		}
	}
	if entry, ok := harness.ResolveEntry(harnessID, harness.FileConfig{}); ok {
		return entry.ConfigurableSettings
	}
	return nil
}

func intersectModelSettings(harnessSettings []harness.ConfigurableSetting, modelRec *values.Record) []harness.ConfigurableSetting {
	if modelRec == nil {
		return harnessSettings
	}
	raw, exists := modelRec.Raw()["configurableSettings"]
	if !exists || raw == nil {
		return harnessSettings
	}
	modelSettings, ok := parseConfigurableSettings(raw)
	if !ok {
		return harnessSettings
	}
	// Explicit empty list on the model disables harness defaults (e.g. Haiku).
	if len(modelSettings) == 0 {
		return nil
	}
	// Only settings allowed by the harness may be configured.
	if len(harnessSettings) == 0 {
		return nil
	}
	byKey := make(map[string]harness.ConfigurableSetting, len(harnessSettings))
	for _, hs := range harnessSettings {
		if k := strings.ToLower(strings.TrimSpace(hs.Key)); k != "" {
			byKey[k] = hs
		}
	}
	var out []harness.ConfigurableSetting
	for _, ms := range modelSettings {
		hs, allowed := byKey[strings.ToLower(strings.TrimSpace(ms.Key))]
		if !allowed {
			continue
		}
		opts := intersectStringOptions(ms.Options, hs.Options)
		if len(ms.Options) > 0 && len(hs.Options) > 0 && len(opts) == 0 {
			continue
		}
		out = append(out, harness.ConfigurableSetting{
			Key:     hs.Key,
			Label:   cmp.Or(strings.TrimSpace(ms.Label), strings.TrimSpace(hs.Label), hs.Key),
			Options: opts,
		})
	}
	return out
}

func intersectStringOptions(modelOpts, harnessOpts []string) []string {
	if len(modelOpts) == 0 {
		return slices.Clone(harnessOpts)
	}
	if len(harnessOpts) == 0 {
		return slices.Clone(modelOpts)
	}
	allowed := make(map[string]bool, len(harnessOpts))
	for _, opt := range harnessOpts {
		if norm := strings.ToLower(strings.TrimSpace(opt)); norm != "" {
			allowed[norm] = true
		}
	}
	var out []string
	for _, opt := range modelOpts {
		if norm := strings.ToLower(strings.TrimSpace(opt)); norm != "" && allowed[norm] {
			out = append(out, opt)
		}
	}
	return out
}

func parseConfigurableSettings(raw any) ([]harness.ConfigurableSetting, bool) {
	if raw == nil {
		return nil, false
	}
	if typed, ok := raw.([]harness.ConfigurableSetting); ok {
		return typed, true
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	trimmed := strings.TrimSpace(string(b))
	if trimmed == "" || trimmed == "null" {
		return nil, false
	}
	var out []harness.ConfigurableSetting
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, false
	}
	if out == nil {
		out = []harness.ConfigurableSetting{}
	}
	return out, true
}

func modelBelongsToHarness(modelRec values.Record, harnessID, defaultModelID string) bool {
	normHarness := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(harnessID), "harness:"))
	if normHarness == "" {
		return false
	}
	modelID := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(modelRec.Ref().ID), "model:"))
	if defaultModelID != "" && modelID == strings.ToLower(strings.TrimPrefix(strings.TrimSpace(defaultModelID), "model:")) {
		return true
	}
	harnesses := modelHarnessIDs(modelRec)
	if len(harnesses) > 0 {
		return slices.Contains(harnesses, normHarness)
	}
	provider := strings.ToLower(strings.TrimSpace(modelRec.Field("provider").DisplayText()))
	switch {
	case normHarness == "claude" || strings.HasPrefix(normHarness, "claude-"):
		return provider == "anthropic"
	case normHarness == "codex" || strings.HasPrefix(normHarness, "codex-"):
		return provider == "openai"
	case normHarness == "gemini" || normHarness == "agy" || normHarness == "antigravity":
		return provider == "google"
	default:
		return false
	}
}

func modelHarnessIDs(rec values.Record) []string {
	var out []string
	add := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			id := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "harness:"))
			if id != "" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	raw := rec.Raw()["harnesses"]
	switch v := raw.(type) {
	case nil:
		// fall through to DisplayText below if needed
	case values.Ref:
		add(v.ID)
	case []values.Ref:
		for _, r := range v {
			add(r.ID)
		}
	case string:
		add(v)
	case []string:
		for _, s := range v {
			add(s)
		}
	case []any:
		for _, item := range v {
			switch elem := item.(type) {
			case values.Ref:
				add(elem.ID)
			case string:
				add(elem)
			case map[string]any:
				if id, ok := elem["id"].(string); ok {
					add(id)
				}
			}
		}
	default:
		add(rec.Field("harnesses").DisplayText())
	}
	return out
}

func refOrTextID(rec values.Record, field, kind string) string {
	if ref, ok := rec.Field(field).AsRef(); ok && !ref.IsZero() {
		return strings.TrimSpace(ref.ID)
	}
	return strings.TrimPrefix(strings.TrimSpace(rec.Field(field).DisplayText()), kind+":")
}

func summarizeAllowedSettings(allowed []harness.ConfigurableSetting) string {
	if len(allowed) == 0 {
		return ""
	}
	parts := make([]string, 0, len(allowed))
	for _, s := range allowed {
		label := cmp.Or(strings.TrimSpace(s.Label), s.Key)
		if len(s.Options) > 0 {
			parts = append(parts, label+": "+strings.Join(s.Options, "/"))
		} else {
			parts = append(parts, label)
		}
	}
	return strings.Join(parts, " · ")
}
