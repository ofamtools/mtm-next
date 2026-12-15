package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

type starterPresetsCatalog struct {
	AgentPresets   []values.Map `json:"agentPresets"`
	ModelPresets   []values.Map `json:"modelPresets"`
	ContextPresets []values.Map `json:"contextPresets"`
	Stages         []values.Map `json:"stages"`
	Pipelines      []values.Map `json:"pipelines"`
	Configs        []values.Map `json:"configs"`
}

type seedSectionCounts struct {
	Created int `json:"created"`
	Skipped int `json:"skipped"`
	Updated int `json:"updated"`
}

func (p *Prototype) stepPipelinePresetsSeed(rs values.RunState, args values.Args) values.RunState {
	raw := config.EmbeddedStarterPresetsJSON()
	if len(raw) == 0 {
		return rs.Fail(fmt.Errorf("pipeline.presets.seed: embedded starter presets catalog is empty"))
	}
	var cat starterPresetsCatalog
	if err := json.Unmarshal(raw, &cat); err != nil {
		return rs.Fail(fmt.Errorf("pipeline.presets.seed: decode starter presets: %w", err))
	}

	force := args.Bool("force", false)
	actor := callActorID(rs, args)
	projectRef, _ := args.Ref("project")

	agentRefs := map[string]values.Ref{}
	modelRefs := map[string]values.Ref{}
	pipelineRefs := map[string]values.Ref{}

	counts := values.Map{}
	var totalCreated, totalSkipped, totalUpdated int
	recordSection := func(name string, c seedSectionCounts) {
		totalCreated += c.Created
		totalSkipped += c.Skipped
		totalUpdated += c.Updated
		counts[name] = values.Map{
			"created": c.Created,
			"skipped": c.Skipped,
			"updated": c.Updated,
		}
	}

	c, err := p.seedPresetSection("agent.profile", cat.AgentPresets, force, actor, agentRefs, buildAgentPresetFields)
	if err != nil {
		return rs.Fail(err)
	}
	recordSection("agentPresets", c)

	c, err = p.seedPresetSection("model", cat.ModelPresets, force, actor, modelRefs, buildModelPresetFields)
	if err != nil {
		return rs.Fail(err)
	}
	recordSection("modelPresets", c)

	c, err = p.seedPresetSection(pipeline.KindContextPreset, cat.ContextPresets, force, actor, nil, buildContextPresetFields)
	if err != nil {
		return rs.Fail(err)
	}
	recordSection("contextPresets", c)

	c, err = p.seedPresetSection(pipeline.KindStage, cat.Stages, force, actor, nil, buildStagePresetFields)
	if err != nil {
		return rs.Fail(err)
	}
	recordSection("stages", c)

	c, err = p.seedPresetSection(pipeline.KindPipeline, cat.Pipelines, force, actor, pipelineRefs, buildPipelinePresetFields)
	if err != nil {
		return rs.Fail(err)
	}
	recordSection("pipelines", c)

	c, err = p.seedPresetSection(pipeline.KindConfig, cat.Configs, force, actor, nil, func(entry values.Map) (string, values.Map) {
		return buildConfigPresetFields(entry, pipelineRefs, agentRefs, modelRefs, projectRef)
	})
	if err != nil {
		return rs.Fail(err)
	}
	recordSection("configs", c)

	toastMsg := fmt.Sprintf("Seeded %d presets (%d skipped)", totalCreated, totalSkipped)
	if totalCreated == 0 && totalUpdated == 0 {
		toastMsg = fmt.Sprintf("All %d presets already seeded", totalSkipped)
	} else if totalUpdated > 0 {
		toastMsg = fmt.Sprintf("Seeded %d presets (%d updated, %d skipped)", totalCreated, totalUpdated, totalSkipped)
	}

	out := rs.WithValue(args.String("as", ""), values.Map{
		"created": totalCreated,
		"skipped": totalSkipped,
		"updated": totalUpdated,
		"counts":  counts,
	})
	return p.pipelineNotify(out, "success", toastMsg)
}

func (p *Prototype) seedPresetSection(
	kind string,
	entries []values.Map,
	force bool,
	actor string,
	outRefs map[string]values.Ref,
	build func(values.Map) (string, values.Map),
) (seedSectionCounts, error) {
	existing, err := p.indexExistingPresets(kind)
	if err != nil {
		return seedSectionCounts{}, fmt.Errorf("pipeline.presets.seed: query %s: %w", kind, err)
	}
	for k, ref := range existing {
		if outRefs != nil {
			outRefs[k] = ref
		}
	}

	var counts seedSectionCounts
	for _, entry := range entries {
		key, fields := build(entry)
		normKey := strings.ToLower(strings.TrimSpace(key))
		if normKey == "" {
			continue
		}
		if ref, exists := existing[normKey]; exists {
			if outRefs != nil {
				outRefs[normKey] = ref
			}
			if !force {
				counts.Skipped++
				continue
			}
			if _, err := p.records.Writer().Patch(ref, fields); err != nil {
				return counts, fmt.Errorf("pipeline.presets.seed: update %s %q: %w", kind, key, err)
			}
			counts.Updated++
			continue
		}

		created, err := p.records.CreateWithOptions(records.CreateSpec{
			Kind:    kind,
			ID:      presetRecordID(entry, key),
			Fields:  fields,
			ActorID: actor,
		})
		if err != nil {
			return counts, fmt.Errorf("pipeline.presets.seed: create %s %q: %w", kind, key, err)
		}
		existing[normKey] = created.Ref()
		if outRefs != nil {
			outRefs[normKey] = created.Ref()
		}
		counts.Created++
	}
	return counts, nil
}

func (p *Prototype) indexExistingPresets(kind string) (map[string]values.Ref, error) {
	set, err := p.records.Query(values.QuerySpec{Kind: kind, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	index := make(map[string]values.Ref, set.Len()*2)
	add := func(k string, ref values.Ref) {
		k = strings.ToLower(strings.TrimSpace(k))
		if k != "" {
			index[k] = ref
		}
	}
	for _, rec := range set.Items() {
		add(rec.Ref().ID, rec.Ref())
		add(rec.Field("slug").DisplayText(), rec.Ref())
		add(rec.Field("name").DisplayText(), rec.Ref())
		add(rec.Field("title").DisplayText(), rec.Ref())
	}
	return index, nil
}

func presetRecordID(entry values.Map, fallbackKey string) string {
	a := values.Args(entry)
	raw := cmp.Or(strings.TrimSpace(a.String("id", "")), strings.TrimSpace(a.String("slug", "")), strings.TrimSpace(fallbackKey))
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		case r == ' ' || r == '/':
			return '-'
		default:
			return -1
		}
	}, raw)
}

func buildAgentPresetFields(entry values.Map) (string, values.Map) {
	a := values.Args(entry)
	name := cmp.Or(strings.TrimSpace(a.String("name", "")), strings.TrimSpace(a.String("title", "")), strings.TrimSpace(a.String("slug", "")))
	key := cmp.Or(strings.TrimSpace(a.String("slug", "")), strings.TrimSpace(a.String("id", "")), name)
	fields := values.Map{"name": name}
	copyStringKeys(fields, entry, "role", "harness", "provider", "model", "reasoningLevel", "systemPrompt", "promptPrefix", "promptSuffix", "defaultCwd", "notes")
	copyListKeys(fields, entry, "tags")
	if v, ok := entry["disabled"].(bool); ok {
		fields["disabled"] = v
	}
	return key, fields
}

func buildModelPresetFields(entry values.Map) (string, values.Map) {
	a := values.Args(entry)
	name := cmp.Or(strings.TrimSpace(a.String("name", "")), strings.TrimSpace(a.String("title", "")), strings.TrimSpace(a.String("slug", "")))
	key := cmp.Or(strings.TrimSpace(a.String("id", "")), strings.TrimSpace(a.String("slug", "")), name)
	fields := values.Map{"name": name}
	copyStringKeys(fields, entry, "provider", "family", "notes")
	if _, hasNotes := fields["notes"]; !hasNotes {
		if desc := strings.TrimSpace(a.String("description", "")); desc != "" {
			fields["notes"] = desc
		}
	}
	copyListKeys(fields, entry, "aliases", "harnesses")
	if _, hasHarnesses := fields["harnesses"]; !hasHarnesses {
		if h := strings.TrimSpace(a.String("harness", "")); h != "" {
			if !strings.HasPrefix(h, "harness:") {
				h = "harness:" + h
			}
			fields["harnesses"] = []string{h}
		}
	}
	if n := a.Int("contextLimit", 0); n > 0 {
		fields["contextLimit"] = n
	}
	return key, fields
}

func buildContextPresetFields(entry values.Map) (string, values.Map) {
	a := values.Args(entry)
	slug := strings.TrimSpace(a.String("slug", ""))
	title := cmp.Or(strings.TrimSpace(a.String("title", "")), slug)
	key := cmp.Or(slug, title)
	officialOnly := true
	if raw, ok := entry["officialOnly"].(bool); ok {
		officialOnly = raw
	}
	fields := values.Map{
		"title":        title,
		"slug":         slug,
		"officialOnly": officialOnly,
	}
	copyStringKeys(fields, entry, "description", "autoTag", "notes")
	copyListKeys(fields, entry, "directories", "subscribeTags", "items", "contexts", "paths")
	if _, hasDirs := fields["directories"]; !hasDirs {
		if paths := stringListArg(a, "paths"); len(paths) > 0 {
			fields["directories"] = paths
		}
	}
	if _, hasItems := fields["items"]; !hasItems {
		if contexts := stringListArg(a, "contexts"); len(contexts) > 0 {
			fields["items"] = contexts
		}
	}
	return key, fields
}

func buildStagePresetFields(entry values.Map) (string, values.Map) {
	a := values.Args(entry)
	slug := strings.TrimSpace(a.String("slug", ""))
	title := cmp.Or(strings.TrimSpace(a.String("title", "")), slug)
	key := cmp.Or(slug, title)
	fields := values.Map{
		"title": title,
		"slug":  slug,
	}
	copyStringKeys(fields, entry, "description", "executor", "basePrompt", "defaultAgent", "recommendedModel", "command", "action", "loopBackTo")
	copyListKeys(fields, entry, "defaultContexts", "checkSchema", "lockArtifacts")
	if n := a.Int("timeoutSec", 0); n > 0 {
		fields["timeoutSec"] = n
	}
	return key, fields
}

func buildPipelinePresetFields(entry values.Map) (string, values.Map) {
	a := values.Args(entry)
	slug := strings.TrimSpace(a.String("slug", ""))
	title := cmp.Or(strings.TrimSpace(a.String("title", "")), slug)
	key := cmp.Or(slug, title)
	defaultQA := true
	if raw, ok := entry["defaultRequireQA"].(bool); ok {
		defaultQA = raw
	}
	stages := stringListArg(a, "stages")
	if len(stages) == 0 {
		stages = stringListArg(a, "stageSlugs")
	}
	fields := values.Map{
		"title":            title,
		"slug":             slug,
		"stages":           stages,
		"defaultRequireQA": defaultQA,
	}
	copyStringKeys(fields, entry, "description", "repoKind")
	return key, fields
}

func buildConfigPresetFields(
	entry values.Map,
	pipelineRefs map[string]values.Ref,
	agentRefs map[string]values.Ref,
	modelRefs map[string]values.Ref,
	projectRef values.Ref,
) (string, values.Map) {
	a := values.Args(entry)
	slug := strings.TrimSpace(a.String("slug", ""))
	title := cmp.Or(strings.TrimSpace(a.String("title", "")), slug)
	key := cmp.Or(slug, title)

	fields := values.Map{
		"title": title,
		"slug":  slug,
	}
	copyStringKeys(fields, entry, "description")
	copyListKeys(fields, entry, "defaultContexts")

	pipeSlug := cmp.Or(strings.TrimSpace(a.String("pipeline", "")), strings.TrimSpace(a.String("pipelineSlug", "")))
	if pipeRef, ok := resolveCatalogRef(pipeSlug, pipeline.KindPipeline, pipelineRefs); ok {
		fields["pipeline"] = pipeRef
	} else if pipeSlug != "" {
		fields["pipeline"] = pipeSlug
	}

	if agent := strings.TrimSpace(a.String("defaultAgent", "")); agent != "" {
		if ref, ok := resolveCatalogRef(agent, "agent.profile", agentRefs); ok {
			fields["defaultAgent"] = ref
		} else {
			fields["defaultAgent"] = agent
		}
	}
	if model := strings.TrimSpace(a.String("defaultModel", "")); model != "" {
		if ref, ok := resolveCatalogRef(model, "model", modelRefs); ok {
			fields["defaultModel"] = ref
		} else {
			fields["defaultModel"] = model
		}
	}

	if rawOverrides, ok := entry["stageOverrides"]; ok && rawOverrides != nil {
		switch v := rawOverrides.(type) {
		case string:
			fields["stageOverrides"] = v
		default:
			if encoded, err := json.Marshal(v); err == nil {
				fields["stageOverrides"] = string(encoded)
			}
		}
	}

	defaultQA := true
	if raw, ok := entry["defaultRequireQA"].(bool); ok {
		defaultQA = raw
	} else if raw, ok := entry["requireQA"].(bool); ok {
		defaultQA = raw
	}
	fields["defaultRequireQA"] = defaultQA

	refinerFlag := false
	switch raw := entry["refinerPreset"].(type) {
	case bool:
		refinerFlag = raw
	case string:
		refinerFlag = strings.EqualFold(strings.TrimSpace(raw), "true") || strings.Contains(strings.ToLower(slug), "refiner")
	}
	fields["refinerPreset"] = refinerFlag

	if !projectRef.IsZero() {
		fields["project"] = projectRef
	}
	return key, fields
}

func resolveCatalogRef(raw, kind string, refs map[string]values.Ref) (values.Ref, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return values.Ref{}, false
	}
	if parsed, ok := values.ParseRef(trimmed); ok {
		return parsed, true
	}
	if ref, ok := refs[strings.ToLower(trimmed)]; ok {
		return ref, true
	}
	return values.Ref{}, false
}

func copyStringKeys(dst, src values.Map, keys ...string) {
	a := values.Args(src)
	for _, k := range keys {
		if s := strings.TrimSpace(a.String(k, "")); s != "" {
			dst[k] = s
		}
	}
}

func copyListKeys(dst, src values.Map, keys ...string) {
	a := values.Args(src)
	for _, k := range keys {
		if items := stringListArg(a, k); len(items) > 0 {
			dst[k] = items
		}
	}
}
