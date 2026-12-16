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

// starterPresetsCatalog is a preset bundle: the embedded starter suite and
// every file pipeline.presets.export writes.
type starterPresetsCatalog struct {
	SchemaVersion  int          `json:"schemaVersion"`
	ModelPresets   []values.Map `json:"modelPresets,omitempty"`
	AgentPresets   []values.Map `json:"agentPresets,omitempty"`
	ContextPresets []values.Map `json:"contextPresets,omitempty"`
	Stages         []values.Map `json:"stages,omitempty"`
	Pipelines      []values.Map `json:"pipelines,omitempty"`
	Configs        []values.Map `json:"configs,omitempty"`
}

type seedSectionCounts struct {
	Created int `json:"created"`
	Skipped int `json:"skipped"`
	Updated int `json:"updated"`
}

// presetImportCounts is what importing a bundle did, in total and by section.
type presetImportCounts struct {
	total    seedSectionCounts
	sections values.Map
}

func (c *presetImportCounts) add(section string, n seedSectionCounts) {
	c.total.Created += n.Created
	c.total.Skipped += n.Skipped
	c.total.Updated += n.Updated
	c.sections[section] = values.Map{"created": n.Created, "skipped": n.Skipped, "updated": n.Updated}
}

func (c presetImportCounts) result() values.Map {
	return values.Map{
		"created": c.total.Created, "skipped": c.total.Skipped, "updated": c.total.Updated, "counts": c.sections,
	}
}

// message reports the counts after verb ("Seeded", "Imported").
func (c presetImportCounts) message(verb string) string {
	switch {
	case c.total.Updated > 0:
		return fmt.Sprintf("%s %d presets (%d updated, %d skipped)", verb, c.total.Created, c.total.Updated, c.total.Skipped)
	case c.total.Created == 0:
		return fmt.Sprintf("All %d presets already %s", c.total.Skipped, strings.ToLower(verb))
	}
	return fmt.Sprintf("%s %d presets (%d skipped)", verb, c.total.Created, c.total.Skipped)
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
	return p.importPresetsStep(rs, args, cat, "pipeline.presets.seed", "Seeded")
}

// importPresetsStep writes cat and reports it: the shared end of
// pipeline.presets.seed and pipeline.presets.import.
func (p *Prototype) importPresetsStep(rs values.RunState, args values.Args, cat starterPresetsCatalog, step, verb string) values.RunState {
	projectRef, _ := args.Ref("project")
	counts, err := p.importStarterPresetsCatalog(cat, args.Bool("force", false), callActorID(rs, args), projectRef)
	if err != nil {
		return rs.Fail(fmt.Errorf("%s: %w", step, err))
	}
	return p.pipelineNotify(rs.WithValue(args.String("as", ""), counts.result()), "success", counts.message(verb))
}

// importStarterPresetsCatalog creates cat's presets, agents and models before
// the configs that point at them. An existing preset is kept unless force is set.
func (p *Prototype) importStarterPresetsCatalog(cat starterPresetsCatalog, force bool, actor string, projectRef values.Ref) (presetImportCounts, error) {
	agentRefs := map[string]values.Ref{}
	modelRefs := map[string]values.Ref{}
	pipelineRefs := map[string]values.Ref{}
	buildConfig := func(entry values.Map) (string, values.Map) {
		return buildConfigPresetFields(entry, pipelineRefs, agentRefs, modelRefs, projectRef)
	}
	counts := presetImportCounts{sections: values.Map{}}
	for _, section := range []struct {
		name, kind string
		entries    []values.Map
		refs       map[string]values.Ref
		build      func(values.Map) (string, values.Map)
	}{
		{"agentPresets", "agent.profile", cat.AgentPresets, agentRefs, buildAgentPresetFields},
		{"modelPresets", "model", cat.ModelPresets, modelRefs, buildModelPresetFields},
		{"contextPresets", pipeline.KindContextPreset, cat.ContextPresets, nil, buildContextPresetFields},
		{"stages", pipeline.KindStage, cat.Stages, nil, buildStagePresetFields},
		{"pipelines", pipeline.KindPipeline, cat.Pipelines, pipelineRefs, buildPipelinePresetFields},
		{"configs", pipeline.KindConfig, cat.Configs, nil, buildConfig},
	} {
		n, err := p.seedPresetSection(section.kind, section.entries, force, actor, section.refs, section.build)
		if err != nil {
			return counts, err
		}
		counts.add(section.name, n)
	}
	return counts, nil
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
		return seedSectionCounts{}, fmt.Errorf("query %s: %w", kind, err)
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
		id := presetRecordID(entry, key)
		idKey := strings.ToLower(id)
		ref, exists := existing[normKey]
		if !exists {
			ref, exists = existing[idKey]
		}
		if exists {
			if outRefs != nil {
				outRefs[normKey], outRefs[idKey] = ref, ref
			}
			if !force {
				counts.Skipped++
				continue
			}
			if _, err := p.records.Writer().Patch(ref, fields); err != nil {
				return counts, fmt.Errorf("update %s %q: %w", kind, key, err)
			}
			counts.Updated++
			continue
		}

		created, err := p.records.CreateWithOptions(records.CreateSpec{
			Kind:    kind,
			ID:      id,
			Fields:  fields,
			ActorID: actor,
		})
		if err != nil {
			return counts, fmt.Errorf("create %s %q: %w", kind, key, err)
		}
		existing[normKey] = created.Ref()
		if outRefs != nil {
			outRefs[normKey], outRefs[idKey] = created.Ref(), created.Ref()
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
	copyStringKeys(fields, entry, "cliModel", "provider", "family", "notes")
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
	if _, hasDirs := entry["directories"]; !hasDirs {
		if paths := stringListArg(a, "paths"); len(paths) > 0 {
			fields["directories"] = paths
		}
	}
	if _, hasItems := entry["items"]; !hasItems {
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
