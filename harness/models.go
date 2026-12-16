package harness

import (
	"bufio"
	"cmp"
	_ "embed"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/mtm-next/internal/configfile"
)

// ModelDefinition is one model found on this machine. CLIModel is the exact
// selector its harness takes (--model CLIModel); Harness is the first harness
// that lists it and Harnesses every one, once definitions are deduplicated.
type ModelDefinition struct {
	Name, Provider, Family, Harness, Source, DefinedIn string
	CLIModel                                           string
	Access                                             string // what the source says about credentials
	ContextLimit                                       int
	Aliases                                            []string
	Harnesses                                          []string
}

// Selector is the exact model argument: the CLI slug, or provider/name.
func (m ModelDefinition) Selector() string {
	if m.CLIModel != "" || m.Provider == "" {
		return cmp.Or(m.CLIModel, m.Name)
	}
	return m.Provider + "/" + m.Name
}

// Available reports whether the source did not rule the model out for lack of
// credentials on this machine.
func (m ModelDefinition) Available() bool { return m.Access != accessNoCredentials }

// NamesRecord reports a configured default that points at a stored model
// record (model:ID) instead of naming a model.
func (m ModelDefinition) NamesRecord() bool { return strings.HasPrefix(m.CLIModel, "model:") }

// HarnessIDs lists every harness known to run the model.
func (m ModelDefinition) HarnessIDs() []string { return mergeNames([]string{m.Harness}, m.Harnesses) }

// merge fills what m lacks from other, another definition of the same selector.
func (m ModelDefinition) merge(other ModelDefinition) ModelDefinition {
	m.Harnesses = mergeNames(m.HarnessIDs(), other.HarnessIDs())
	m.Harness = cmp.Or(m.Harness, other.Harness)
	m.Provider = cmp.Or(m.Provider, other.Provider)
	m.Family = cmp.Or(m.Family, other.Family)
	m.CLIModel = cmp.Or(m.CLIModel, other.CLIModel)
	m.ContextLimit = cmp.Or(m.ContextLimit, other.ContextLimit)
	m.Aliases = mergeNames(m.Aliases, other.Aliases)
	if !m.Available() {
		m.Access = other.Access
	}
	return m
}

// accessNoCredentials is how o-ai reports a catalog model the harness has no
// credentials for.
const accessNoCredentials = "no configured credentials reported"

//go:embed model_sources.json
var modelSourcesJSON []byte

// modelSource is one config file to read. Qualified marks a harness whose
// selector is provider/model instead of the bare model name.
type modelSource struct {
	Harness, Path, Format string
	Providers, Qualified  bool
}

func DiscoverModels(home, harnessFile string) []ModelDefinition {
	var sources []modelSource
	if err := json.Unmarshal(modelSourcesJSON, &sources); err != nil {
		panic("invalid embedded model sources")
	}
	var rows []ModelDefinition
	for _, src := range sources {
		if home == "" {
			break
		}
		path := filepath.Join(home, src.Path)
		rows = append(rows, readModelSource(path, src)...)
	}
	for _, def := range DiscoverDefinitions(harnessFile, "", nil) {
		if def.Source != "user" {
			continue
		}
		for _, model := range []struct{ name, source string }{{def.DefaultModel, "defaultModel"}, {def.CommandModel, "command model flag"}} {
			rows = appendModel(rows, model.name, "", def.ID, model.source, harnessFile)
		}
	}
	return rows
}

func readModelSource(path string, src modelSource) []ModelDefinition {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	reader := io.LimitReader(file, 4<<20)
	if src.Format == "toml" {
		return readTOMLModels(reader, path, src.Harness)
	}
	return readJSONModels(reader, path, src)
}

func readTOMLModels(reader io.Reader, path, harnessID string) []ModelDefinition {
	model, provider := "", ""
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			break
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "model", "model_provider":
			value = strings.TrimSpace(value)
			if len(value) < 2 || (value[0] != '\'' && value[0] != '"') {
				continue
			}
			if text, _, ok := strings.Cut(value[1:], string(value[0])); ok {
				if strings.TrimSpace(key) == "model" {
					model = text
				} else {
					provider = text
				}
			}
		}
	}
	return appendModel(nil, model, provider, harnessID, "harness config", path)
}

type localModel struct {
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	Family       string `json:"family"`
	ContextLimit int    `json:"contextLimit"`
	Aliases      []string
	Limit        struct{ Context int }
}

func (m *localModel) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &m.Name)
	}
	type fields localModel
	return json.Unmarshal(data, (*fields)(m))
}

func readJSONModels(reader io.Reader, path string, src modelSource) []ModelDefinition {
	var config struct {
		Model           localModel
		SmallModel      localModel `json:"small_model"`
		DefaultModel    localModel
		DefaultProvider string
		Provider        map[string]struct{ Models map[string]localModel }
		Providers       map[string]struct{ Models []catalogModel }
	}
	raw, err := io.ReadAll(reader)
	if err != nil || json.Unmarshal(configfile.StripJSONC(raw), &config) != nil {
		return nil
	}
	var rows []ModelDefinition
	for _, input := range []struct {
		source string
		model  localModel
	}{{"model", config.Model}, {"defaultModel", config.DefaultModel}, {"small_model", config.SmallModel}} {
		provider := input.model.Provider
		if provider == "" {
			provider = config.DefaultProvider
		}
		prior := len(rows)
		rows = appendModel(rows, input.model.Name, provider, src.Harness, input.source, path)
		if len(rows) > prior {
			row := &rows[len(rows)-1]
			row.Family = input.model.Family
			if src.Qualified && row.Provider != "" {
				row.CLIModel = row.Provider + "/" + row.Name
			}
		}
	}

	if src.Providers {
		for _, provider := range slices.Sorted(maps.Keys(config.Provider)) {
			models := config.Provider[provider].Models
			for _, id := range slices.Sorted(maps.Keys(models)) {
				model := models[id]
				prior := len(rows)
				rows = appendModel(rows, id, provider, src.Harness, "provider model", path)
				if len(rows) > prior {
					row := &rows[len(rows)-1]
					row.Family, row.ContextLimit, row.Aliases = model.Family, max(model.ContextLimit, model.Limit.Context), model.Aliases
					row.CLIModel = provider + "/" + id
				}
			}
		}
		for _, provider := range slices.Sorted(maps.Keys(config.Providers)) {
			for _, model := range config.Providers[provider].Models {
				prior := len(rows)
				rows = appendModel(rows, model.ID, provider, src.Harness, "provider model", path)
				if len(rows) > prior {
					row := &rows[len(rows)-1]
					row.ContextLimit, row.CLIModel = model.contextLimit(), provider+"/"+model.ID
				}
			}
		}
	}
	return rows
}

func appendModel(rows []ModelDefinition, name, provider, harnessID, source, path string) []ModelDefinition {
	name = strings.TrimSpace(name)
	if name == "" {
		return rows
	}
	selector := name
	if prefix, model, ok := strings.Cut(name, "/"); ok && strings.TrimSpace(model) != "" && (provider == "" || provider == prefix) {
		provider, name = prefix, model
	}
	return append(rows, ModelDefinition{Name: name, CLIModel: selector, Provider: provider, Harness: harnessID, Source: source, DefinedIn: path, Aliases: []string{}})
}

// catalogModel is one entry of an OpenAI-compatible model list.
type catalogModel struct {
	ID            string `json:"id"`
	ContextWindow int    `json:"contextWindow"`
	ContextLength int    `json:"context_length"`
}

func (m catalogModel) contextLimit() int { return cmp.Or(m.ContextWindow, m.ContextLength) }

// ParseOpenCodeModels reads the provider/model lines `opencode models` prints;
// blank lines, headers and log lines are skipped.
func ParseOpenCodeModels(output string) []ModelDefinition {
	var rows []ModelDefinition
	for line := range strings.Lines(output) {
		line = strings.TrimSpace(line)
		provider, name, ok := strings.Cut(line, "/")
		if !ok || provider == "" || name == "" || strings.ContainsAny(line, " \t") || strings.HasSuffix(provider, ":") {
			continue
		}
		rows = appendModel(rows, line, "", "opencode", "opencode models", "opencode models")
	}
	return rows
}

// ParseOpenAIModelsJSON reads an OpenAI-compatible {"data":[{"id":...}]} list,
// as served by gateways. The listed id is the exact selector.
func ParseOpenAIModelsJSON(raw []byte, provider, harnessID, source, definedIn string) []ModelDefinition {
	var list struct{ Data []catalogModel }
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var rows []ModelDefinition
	for _, model := range list.Data {
		prior := len(rows)
		rows = appendModel(rows, model.ID, provider, harnessID, source, definedIn)
		if len(rows) > prior {
			rows[len(rows)-1].ContextLimit = model.contextLimit()
		}
	}
	return rows
}

// oaiModel is one row of `o-ai model list`: its facts sit under data, or on
// the row itself.
type oaiModel struct {
	ID, Name, Slug, CLISlug, Provider, Harness, Family, Source, Access string
	ContextLimit                                                       int
	Data                                                               *oaiModel
}

// ParseOAIModelsJSON reads `o-ai model list --format json`: an array of rows
// or a {"models":[...]} envelope.
func ParseOAIModelsJSON(raw []byte) []ModelDefinition {
	var list []oaiModel
	if json.Unmarshal(raw, &list) != nil {
		var envelope struct{ Models []oaiModel }
		if json.Unmarshal(raw, &envelope) != nil {
			return nil
		}
		list = envelope.Models
	}
	var rows []ModelDefinition
	for _, row := range list {
		if row.Data != nil {
			row = *row.Data
		}
		if row.Provider == "unresolved" {
			row.Provider = ""
		}
		name := strings.TrimSpace(cmp.Or(row.Slug, row.Name, row.ID))
		if name == "" {
			continue
		}
		rows = append(rows, ModelDefinition{
			Name: name, CLIModel: strings.TrimSpace(cmp.Or(row.CLISlug, row.Slug, row.Name, row.ID)),
			Provider: row.Provider, Family: row.Family, Harness: normalizeID(row.Harness), Access: row.Access,
			Source: cmp.Or(row.Source, "o-ai model list"), DefinedIn: "o-ai model list", ContextLimit: row.ContextLimit, Aliases: []string{},
		})
	}
	return rows
}

// DedupeModels keeps one definition per selector, in first-seen order, each
// with everything any of its occurrences says.
func DedupeModels(models []ModelDefinition) []ModelDefinition {
	index := make(map[string]int, len(models))
	out := make([]ModelDefinition, 0, len(models))
	for _, model := range models {
		key := strings.ToLower(model.Selector())
		if key == "" {
			continue
		}
		if at, seen := index[key]; seen {
			out[at] = out[at].merge(model)
			continue
		}
		index[key] = len(out)
		model.Harnesses = model.HarnessIDs()
		out = append(out, model)
	}
	return out
}

// mergeNames joins lists without blanks or case-insensitive repeats.
func mergeNames(lists ...[]string) []string {
	out := []string{}
	for _, name := range slices.Concat(lists...) {
		if name = strings.TrimSpace(name); name != "" && !slices.ContainsFunc(out, func(have string) bool { return strings.EqualFold(have, name) }) {
			out = append(out, name)
		}
	}
	return out
}
