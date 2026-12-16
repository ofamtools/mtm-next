package subsystems

import (
	"cmp"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/values"
)

// pipelineLaunch holds the run-level launch overrides pipeline.start accepts at the top
// level: they beat config and stage defaults, and per-stage overrides still beat them.
type pipelineLaunch struct {
	harness       string
	model         string
	agentProfile  values.Ref
	prompt        string
	contextPreset values.Ref
}

// pipelineLaunchArgs reads harness, model, agentProfile, prompt and contextPreset from args.
func (p *Prototype) pipelineLaunchArgs(args values.Args) (pipelineLaunch, error) {
	profile, err := p.resolvePipelineRef(args, "agentProfile", data.KindAgentProfile)
	if err != nil {
		return pipelineLaunch{}, err
	}
	preset, err := p.resolvePipelineRef(args, "contextPreset", pipeline.KindContextPreset)
	if err != nil {
		return pipelineLaunch{}, err
	}
	return pipelineLaunch{
		harness:       launchSlug(args, "harness"),
		model:         launchSlug(args, "model"),
		agentProfile:  profile,
		prompt:        strings.TrimSpace(args.String("prompt", "")),
		contextPreset: preset,
	}, nil
}

// apply copies the launch overrides onto spec.
func (l pipelineLaunch) apply(spec *pipeline.RunSpec) {
	spec.DefaultHarness = l.harness
	spec.DefaultModel = l.model
	spec.DefaultAgentProfile = l.agentProfile
	spec.AppendPrompt = l.prompt
	spec.ContextPresetRef = l.contextPreset
}

// launchSlug reads a harness or model given as a ref (its id) or a plain slug.
func launchSlug(args values.Args, key string) string {
	if ref, ok := args.Ref(key); ok && !ref.IsZero() {
		return strings.TrimSpace(ref.ID)
	}
	return strings.TrimSpace(args.String(key, ""))
}

// pipelineStartRequireQA picks requireQA: the explicit arg, then the config's default, then
// the pipeline's default, then the pipeline.qa.defaultRequired setting. Nil when nothing
// was named to start from.
func (p *Prototype) pipelineStartRequireQA(args values.Args, cfgRef, pipeRef values.Ref) *bool {
	if _, explicit := args["requireQA"]; explicit {
		return pipeline.Bool(args.Bool("requireQA", true))
	}
	source := cmp.Or(cfgRef, pipeRef) // a config's own default comes first; it falls to the setting
	if source.IsZero() {
		return nil
	}
	if rec, err := p.reader.Load(source); err == nil {
		if b, ok := rec.Field("defaultRequireQA").AsBool(); ok {
			return pipeline.Bool(b)
		}
	}
	return pipeline.Bool(p.settings.Bool("pipeline.qa.defaultRequired", true))
}

// expandPipelineConfigPreset projects a pipeline.config preset into the launch slots
// pipeline.start takes (pipeline, agentProfile or harness, model, contextPreset,
// requireQA) and a parallel map of human labels for each slot, so a composer can fill
// its fixed slots from one pick.
func (p *Prototype) expandPipelineConfigPreset(cfgRef values.Ref) (values.Map, values.Map) {
	vals, labels := values.Map{}, values.Map{}
	if p.reader == nil || cfgRef.IsZero() {
		return vals, labels
	}
	cfg, err := p.reader.Load(cfgRef)
	if err != nil {
		return vals, labels
	}
	vals["config"], labels["config"] = cfgRef, p.launchLabel(cfgRef, "")

	if pipeRef, ok := p.launchRef(cfg.Field("pipeline"), pipeline.KindPipeline); ok {
		vals["pipeline"], labels["pipeline"] = pipeRef, p.launchLabel(pipeRef, "")
	}
	if agent, ok := p.launchRef(cfg.Field("defaultAgent"), data.KindAgentProfile); ok {
		vals["agentProfile"], labels["agentProfile"] = agent, p.launchLabel(agent, "")
	} else if slug := launchFieldText(cfg.Field("defaultAgent")); slug != "" {
		vals["harness"], labels["harness"] = slug, slug
	}
	if model := launchFieldText(cfg.Field("defaultModel")); model != "" {
		label := model
		if ref, ok := p.launchRef(cfg.Field("defaultModel"), data.PresetKindModel); ok {
			model, label = ref.ID, p.launchLabel(ref, model)
		}
		vals["model"], labels["model"] = model, label
	}
	if contexts := stringListArg(values.Args(cfg.Raw()), "defaultContexts"); len(contexts) > 0 {
		if ref, err := p.resolvePipelineRef(values.Args{"c": contexts[0]}, "c", pipeline.KindContextPreset); err == nil && !ref.IsZero() {
			vals["contextPreset"], labels["contextPreset"] = ref, p.launchLabel(ref, contexts[0])
		}
	}
	requireQA := p.pipelineStartRequireQA(values.Args{}, cfgRef, values.Ref{})
	vals["requireQA"] = *requireQA
	labels["requireQA"] = map[bool]string{true: "QA required", false: "No QA"}[*requireQA]
	return vals, labels
}

// launchRef reads field as a ref of kind: a stored ref, a "kind:id" string, or a slug.
func (p *Prototype) launchRef(field values.Field, kind string) (values.Ref, bool) {
	if ref, ok := field.AsRef(); ok && !ref.IsZero() {
		return ref, ref.Kind == kind
	}
	raw := launchFieldText(field)
	if raw == "" {
		return values.Ref{}, false
	}
	ref, err := p.resolvePipelineRef(values.Args{"v": raw}, "v", kind)
	return ref, err == nil && !ref.IsZero() && ref.Kind == kind
}

// launchLabel names ref by its record's title, else fallback, else the ref's id.
func (p *Prototype) launchLabel(ref values.Ref, fallback string) string {
	if rec, err := p.reader.Load(ref); err == nil {
		if title := strings.TrimSpace(rec.Title()); title != "" {
			return title
		}
		if slug := strings.TrimSpace(rec.Field("slug").DisplayText()); slug != "" {
			return slug
		}
	}
	return cmp.Or(strings.TrimSpace(fallback), ref.ID)
}

func launchFieldText(field values.Field) string {
	if ref, ok := field.AsRef(); ok && !ref.IsZero() {
		return ref.String()
	}
	return strings.TrimSpace(field.DisplayText())
}
