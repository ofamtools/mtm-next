package subsystems

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

// modelProbeTimeout bounds each live model listing. Probes run side by side,
// so it also bounds the wait for all of them.
const modelProbeTimeout = 3 * time.Second

// modelProbe is one command that lists the models a tool can reach.
type modelProbe struct {
	argv  []string
	parse func(stdout string) []harness.ModelDefinition
}

var modelProbes = []modelProbe{
	{[]string{"opencode", "models"}, harness.ParseOpenCodeModels},
	{[]string{"o-ai", "model", "list", "--format", "json"}, func(stdout string) []harness.ModelDefinition {
		return harness.ParseOAIModelsJSON([]byte(stdout))
	}},
}

// stepPipelineMachineScan stores the models this machine's harnesses can run
// and a context preset for the repository at dir.
func (p *Prototype) stepPipelineMachineScan(rs values.RunState, args values.Args) values.RunState {
	dryRun := args.Bool("dryRun", false)
	actor := callActorID(rs, args)
	home, _ := os.UserHomeDir()

	found := harness.DiscoverModels(home, harness.DefaultConfigPath())
	probes := []values.Map{}
	if args.Bool("includeLiveProbes", true) {
		var live []harness.ModelDefinition
		live, probes = p.probeModels(context.Background())
		found = append(found, live...)
	}
	total := len(found)
	if !args.Bool("includeUnavailable", false) {
		found = slices.DeleteFunc(found, func(m harness.ModelDefinition) bool { return !m.Available() })
	}
	unavailable := total - len(found)
	found = slices.DeleteFunc(found, harness.ModelDefinition.NamesRecord)

	models, err := p.newModelSync(dryRun, actor)
	if err != nil {
		return rs.Fail(fmt.Errorf("pipeline.machine.scan: %w", err))
	}
	for _, model := range harness.DedupeModels(found) {
		if err := models.upsert(model); err != nil {
			return rs.Fail(fmt.Errorf("pipeline.machine.scan: model %s: %w", model.Selector(), err))
		}
	}
	out := models.result()
	out["dryRun"], out["probes"], out["modelsUnavailable"] = dryRun, probes, unavailable
	out["contextPreset"], out["contextPaths"] = values.Ref{}, []string{}
	summary := models.summary()
	for _, probe := range probes {
		if probe["ok"] == false {
			summary += fmt.Sprintf(" · no answer from %s", probe["command"])
		}
	}
	if unavailable > 0 {
		summary += fmt.Sprintf(" · %d without credentials left out", unavailable)
	}
	if args.Bool("includeContext", true) {
		scan := harness.ScanRepoContext(p.scanDir(rs, args, home), home)
		if !scan.Empty() {
			ref, change, err := p.upsertRepoContext(scan, dryRun, actor)
			if err != nil {
				return rs.Fail(fmt.Errorf("pipeline.machine.scan: context preset: %w", err))
			}
			out["contextPreset"], out["contextPaths"] = ref, scan.Files
			summary += fmt.Sprintf(" · context %s %s", ref.ID, change)
		}
	}
	if dryRun {
		summary = "Preview, nothing saved: " + summary
	}
	out["summary"] = summary
	return p.pipelineNotify(rs.WithValue(args.String("as", ""), out), "success", summary)
}

// scanDir is the directory to scan for context: dir, the calling pane's
// working directory, or the workspace root.
func (p *Prototype) scanDir(rs values.RunState, args values.Args, home string) string {
	if dir := strings.TrimSpace(args.String("dir", "")); dir != "" {
		return shellio.ExpandHome(dir, home)
	}
	if id := callPaneID(rs, args); id != "" {
		if pane, err := p.reader.Load(values.Ref{Kind: data.KindPane, ID: id}); err == nil {
			if cwd := strings.TrimSpace(pane.Field("cwd").DisplayText()); cwd != "" {
				return shellio.ExpandHome(cwd, home)
			}
		}
	}
	if p.filesystem != nil {
		return p.filesystem.Root()
	}
	cwd, _ := os.Getwd()
	return cwd
}

// probeModels runs every model listing at once. A missing or failing command
// contributes no models; its report says why.
func (p *Prototype) probeModels(ctx context.Context) ([]harness.ModelDefinition, []values.Map) {
	found := make([][]harness.ModelDefinition, len(modelProbes))
	reports := make([]values.Map, len(modelProbes))
	var wg sync.WaitGroup
	for i, probe := range modelProbes {
		wg.Go(func() {
			res := p.shell.Run(ctx, shellio.Request{Argv: probe.argv, Limit: 16 << 20, Timeout: modelProbeTimeout})
			if res.OK() {
				found[i] = probe.parse(res.Stdout)
			}
			problem := res.Error
			if problem == "" && res.ExitCode != 0 {
				problem = fmt.Sprintf("exit %d", res.ExitCode)
			}
			reports[i] = values.Map{
				"command": strings.Join(probe.argv, " "), "ok": res.OK(), "models": len(found[i]), "error": problem,
			}
		})
	}
	wg.Wait()
	return slices.Concat(found...), reports
}

// modelSync writes discovered models over the stored model records.
type modelSync struct {
	proto      *Prototype
	dryRun     bool
	actor      string
	stored     map[values.Ref]values.Record
	bySelector map[string]values.Ref   // cliModel, then ID, then aliases
	byName     map[string][]values.Ref // names; several records may share one
	rows       []values.Map
	counts     map[string]int
	providers  []string
}

func (p *Prototype) newModelSync(dryRun bool, actor string) (*modelSync, error) {
	set, err := p.records.Query(values.QuerySpec{Kind: "model", IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	s := &modelSync{
		proto: p, dryRun: dryRun, actor: actor,
		stored: map[values.Ref]values.Record{}, bySelector: map[string]values.Ref{}, byName: map[string][]values.Ref{},
		rows: []values.Map{}, counts: map[string]int{}, providers: []string{},
	}
	index := func(ref values.Ref, keys ...string) {
		for _, key := range keys {
			key = strings.ToLower(strings.TrimSpace(key))
			if _, taken := s.bySelector[key]; key != "" && !taken {
				s.bySelector[key] = ref
			}
		}
	}
	items := set.Items()
	for _, rec := range items {
		s.stored[rec.Ref()] = rec
		index(rec.Ref(), rec.Field("cliModel").DisplayText())
		name := strings.ToLower(strings.TrimSpace(rec.Field("name").DisplayText()))
		s.byName[name] = append(s.byName[name], rec.Ref())
	}
	for _, rec := range items {
		index(rec.Ref(), rec.Ref().ID)
	}
	for _, rec := range items {
		index(rec.Ref(), recordStringList(rec, "aliases")...)
	}
	return s, nil
}

// upsert fills in the stored record for model, or creates one.
func (s *modelSync) upsert(model harness.ModelDefinition) error {
	rec, exists := s.match(model)
	change, ref := "skipped", rec.Ref()
	switch {
	case !exists:
		change = "created"
		ref = values.Ref{Kind: "model", ID: modelRecordID(model)}
		if !s.dryRun {
			created, err := s.proto.records.CreateWithOptions(records.CreateSpec{
				Kind: "model", ID: ref.ID, Fields: modelFields(model), ActorID: s.actor,
			})
			if err != nil {
				return err
			}
			ref = created.Ref()
		}
	case rec.Field("archiveStatus").DisplayText() != "archived":
		fields := missingModelFields(rec, model)
		if len(fields) == 0 {
			break
		}
		change = "updated"
		if !s.dryRun {
			if _, err := s.proto.records.PatchWithOptions(records.PatchSpec{Ref: ref, Fields: fields, ActorID: s.actor}); err != nil {
				return err
			}
		}
		merged := rec.Raw()
		for name, value := range fields {
			merged[name] = value
		}
		s.stored[ref] = rec.WithProperties(merged)
	}
	s.report(ref, model, change)
	return nil
}

// match finds the stored record model describes. The same name alone is not
// enough when the record already launches with another selector, or runs in
// other harnesses: those need their own selector.
func (s *modelSync) match(model harness.ModelDefinition) (values.Record, bool) {
	selector := strings.ToLower(model.Selector())
	if ref, ok := s.bySelector[selector]; ok {
		return s.stored[ref], true
	}
	for _, name := range []string{selector, strings.ToLower(model.Name)} {
		for _, ref := range s.byName[name] {
			rec := s.stored[ref]
			provider := rec.Field("provider").DisplayText()
			if rec.Field("cliModel").DisplayText() != "" ||
				provider != "" && model.Provider != "" && !strings.EqualFold(provider, model.Provider) {
				continue
			}
			runs := recordStringList(rec, "harnesses")
			if name == selector || len(runs) == 0 || slices.ContainsFunc(harnessRefs(model), func(ref string) bool { return slices.Contains(runs, ref) }) {
				return rec, true
			}
		}
	}
	ref, ok := s.bySelector[strings.ToLower(modelRecordID(model))]
	return s.stored[ref], ok
}

func (s *modelSync) report(ref values.Ref, model harness.ModelDefinition, change string) {
	s.counts[change]++
	if model.Provider != "" && !slices.Contains(s.providers, model.Provider) {
		s.providers = append(s.providers, model.Provider)
	}
	s.rows = append(s.rows, values.Map{
		"id": ref.ID, "name": model.Name, "cliModel": model.Selector(), "provider": model.Provider,
		"harness": model.Harness, "source": model.Source, "change": change,
	})
}

func (s *modelSync) result() values.Map {
	slices.Sort(s.providers)
	return values.Map{
		"providers": s.providers, "models": s.rows,
		"modelsCreated": s.counts["created"], "modelsUpdated": s.counts["updated"], "modelsSkipped": s.counts["skipped"],
	}
}

func (s *modelSync) summary() string {
	return fmt.Sprintf("%d models from %d providers: %d new, %d updated, %d unchanged",
		len(s.rows), len(s.providers), s.counts["created"], s.counts["updated"], s.counts["skipped"])
}

func modelRecordID(model harness.ModelDefinition) string {
	return presetRecordID(nil, model.Selector())
}

func harnessRefs(model harness.ModelDefinition) []string {
	ids := model.HarnessIDs()
	refs := make([]string, len(ids))
	for i, id := range ids {
		refs[i] = "harness:" + id
	}
	return refs
}

// modelFields is the new record for model. It is the model as discovered, so
// it holds no notes.
func modelFields(model harness.ModelDefinition) values.Map {
	fields := values.Map{"name": model.Name, "cliModel": model.Selector()}
	for name, text := range map[string]string{"provider": model.Provider, "family": model.Family} {
		if text != "" {
			fields[name] = text
		}
	}
	if model.ContextLimit > 0 {
		fields["contextLimit"] = model.ContextLimit
	}
	if len(model.Aliases) > 0 {
		fields["aliases"] = model.Aliases
	}
	if refs := harnessRefs(model); len(refs) > 0 {
		fields["harnesses"] = refs
	}
	return fields
}

// missingModelFields is what model adds to rec: blank properties, new aliases
// and new harnesses. A value rec already has is the owner's and stays.
func missingModelFields(rec values.Record, model harness.ModelDefinition) values.Map {
	fields := modelFields(model)
	for name, value := range fields {
		switch value := value.(type) {
		case []string:
			have := recordStringList(rec, name)
			joined := mergeLists(have, value)
			if len(joined) == len(have) {
				delete(fields, name)
				continue
			}
			fields[name] = joined
		case int:
			if text := rec.Field(name).DisplayText(); text != "" && text != "0" {
				delete(fields, name)
			}
		default:
			if rec.Field(name).DisplayText() != "" {
				delete(fields, name)
			}
		}
	}
	// A one-word name is already the selector the launcher uses.
	if name := rec.Field("name").DisplayText(); name != "" && !strings.ContainsAny(name, " \t") && !strings.EqualFold(name, model.Name) {
		delete(fields, "cliModel")
	}
	return fields
}

// mergeLists appends the items of more that have lacks.
func mergeLists(have, more []string) []string {
	out := slices.Clone(have)
	for _, item := range more {
		if !slices.ContainsFunc(out, func(s string) bool { return strings.EqualFold(s, item) }) {
			out = append(out, item)
		}
	}
	return out
}

// upsertRepoContext stores scan as a context preset, adding what an existing
// one lacks and leaving its title, description and notes alone.
func (p *Prototype) upsertRepoContext(scan harness.RepoContextScan, dryRun bool, actor string) (values.Ref, string, error) {
	ref := values.Ref{Kind: pipeline.KindContextPreset, ID: scan.Slug}
	lists := map[string][]string{"paths": scan.Files, "directories": scan.AllDirectories(), "subscribeTags": scan.Tags}
	existing, err := p.indexExistingPresets(ref.Kind)
	if err != nil {
		return ref, "", err
	}
	if found, ok := existing[scan.Slug]; ok {
		rec, err := p.records.Load(found)
		if err != nil {
			return found, "", err
		}
		patch := values.Map{}
		for name, items := range lists {
			have := recordStringList(rec, name)
			if joined := mergeLists(have, items); len(joined) > len(have) {
				patch[name] = joined
			}
		}
		if len(patch) == 0 || rec.Field("archiveStatus").DisplayText() == "archived" {
			return found, "unchanged", nil
		}
		if !dryRun {
			_, err = p.records.PatchWithOptions(records.PatchSpec{Ref: found, Fields: patch, ActorID: actor})
		}
		return found, "updated", err
	}
	if dryRun {
		return ref, "created", nil
	}
	fields := values.Map{
		"title": scan.Name + " repository", "slug": scan.Slug, "officialOnly": true,
		"description": fmt.Sprintf("Guides, docs and skills found in the %s repository.", scan.Name),
	}
	for name, items := range lists {
		fields[name] = items
	}
	created, err := p.records.CreateWithOptions(records.CreateSpec{Kind: ref.Kind, ID: ref.ID, Fields: fields, ActorID: actor})
	if err != nil {
		return ref, "", err
	}
	return created.Ref(), "created", nil
}

// presetKinds are the kinds a bundle carries, in setup order.
var presetKinds = []string{
	"model", "agent.profile", pipeline.KindContextPreset, pipeline.KindStage, pipeline.KindPipeline, pipeline.KindConfig,
}

// section is where the bundle keeps presets of kind, and its JSON name.
func (c *starterPresetsCatalog) section(kind string) (*[]values.Map, string) {
	switch kind {
	case "model":
		return &c.ModelPresets, "modelPresets"
	case "agent.profile":
		return &c.AgentPresets, "agentPresets"
	case pipeline.KindContextPreset:
		return &c.ContextPresets, "contextPresets"
	case pipeline.KindStage:
		return &c.Stages, "stages"
	case pipeline.KindPipeline:
		return &c.Pipelines, "pipelines"
	case pipeline.KindConfig:
		return &c.Configs, "configs"
	}
	return nil, ""
}

// presetBundleVersion is the bundle layout this build reads and writes.
const presetBundleVersion = 1

func (p *Prototype) stepPipelinePresetsExport(rs values.RunState, args values.Args) values.RunState {
	fail := func(err error) values.RunState { return rs.Fail(fmt.Errorf("pipeline.presets.export: %w", err)) }
	kinds := stringListArg(args, "kinds")
	if len(kinds) == 0 {
		kinds = presetKinds
	}
	cat := starterPresetsCatalog{SchemaVersion: presetBundleVersion}
	counts, total := values.Map{}, 0
	for _, kind := range kinds {
		entries, name := cat.section(strings.TrimSpace(kind))
		if entries == nil {
			return fail(fmt.Errorf("unknown kind %q; use %s", kind, strings.Join(presetKinds, ", ")))
		}
		set, err := p.records.Query(values.QuerySpec{Kind: strings.TrimSpace(kind)})
		if err != nil {
			return fail(err)
		}
		*entries = make([]values.Map, 0, set.Len())
		for _, rec := range set.Items() {
			*entries = append(*entries, presetEntry(rec))
		}
		slices.SortFunc(*entries, func(a, b values.Map) int { return cmp.Compare(fmt.Sprint(a["id"]), fmt.Sprint(b["id"])) })
		counts[name] = len(*entries)
		total += len(*entries)
	}
	encoded, err := json.MarshalIndent(cat, "", "  ")
	if err != nil {
		return fail(err)
	}
	var bundle values.Map
	if err := json.Unmarshal(encoded, &bundle); err != nil {
		return fail(err)
	}
	path := bundlePath(args)
	message := fmt.Sprintf("Exported %d presets", total)
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
			return fail(err)
		}
		message += " to " + path
	}
	out := rs.WithValue(args.String("as", ""), values.Map{"path": path, "counts": counts, "bundle": bundle})
	return p.pipelineNotify(out, "success", message)
}

// presetEntry is rec as a bundle entry: its ID, its slug and every property
// its noun declares that has a value. References are written as bare IDs.
func presetEntry(rec values.Record) values.Map {
	id := rec.Ref().ID
	entry := values.Map{"id": id, "slug": id}
	for _, def := range rec.Schema().Fields {
		if data.IsUniversalField(def.Name) {
			continue
		}
		field := rec.Field(def.Name)
		if def.Kind == values.FieldList {
			// An empty list is kept, so importing does not fall back to another field.
			entry[def.Name] = append([]string{}, recordStringList(rec, def.Name)...)
			continue
		}
		if field.IsEmptyValue() {
			continue
		}
		entry[def.Name] = field.Value
		switch value := field.Value.(type) {
		case []string, []any:
			entry[def.Name] = recordStringList(rec, def.Name)
		case string:
			var overrides values.Map
			if def.Name == "stageOverrides" && json.Unmarshal([]byte(value), &overrides) == nil {
				entry[def.Name] = overrides
			}
		}
		if def.Kind == values.FieldRef {
			if ref, ok := field.AsRef(); ok {
				entry[def.Name] = ref.ID
			}
		}
	}
	return entry
}

func (p *Prototype) stepPipelinePresetsImport(rs values.RunState, args values.Args) values.RunState {
	cat, err := readPresetBundle(args)
	if err != nil {
		return rs.Fail(fmt.Errorf("pipeline.presets.import: %w", err))
	}
	return p.importPresetsStep(rs, args, cat, "pipeline.presets.import", "Imported")
}

// readPresetBundle decodes the bundle given inline (JSON text, or the value
// pipeline.presets.export returned) or in the file at path.
func readPresetBundle(args values.Args) (starterPresetsCatalog, error) {
	var cat starterPresetsCatalog
	raw := []byte(strings.TrimSpace(args.String("bundle", "")))
	path := bundlePath(args)
	var err error
	if inline, ok := args["bundle"].(values.Map); ok {
		raw, err = json.Marshal(inline)
	} else if len(raw) == 0 && path != "" {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return cat, err
	}
	if len(raw) == 0 {
		return cat, errors.New("give a bundle file in path, or its JSON in bundle")
	}
	if err := json.Unmarshal(raw, &cat); err != nil {
		return cat, fmt.Errorf("read bundle: %w", err)
	}
	if cat.SchemaVersion != presetBundleVersion {
		return cat, fmt.Errorf("bundle has schemaVersion %d; this build reads %d", cat.SchemaVersion, presetBundleVersion)
	}
	return cat, nil
}

// bundlePath is the path argument with ~ expanded, or "".
func bundlePath(args values.Args) string {
	path := strings.TrimSpace(args.String("path", ""))
	if path == "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	return shellio.ExpandHome(path, home)
}
