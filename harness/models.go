package harness

import (
	"bufio"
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

type ModelDefinition struct {
	Name, Provider, Family, Harness, Source, DefinedIn string
	ContextLimit                                       int
	Aliases                                            []string
}

//go:embed model_sources.json
var modelSourcesJSON []byte

type modelSource struct {
	Harness, Path, Format string
	Providers             bool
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
			rows[len(rows)-1].Family = input.model.Family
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
	if prefix, model, ok := strings.Cut(name, "/"); ok && strings.TrimSpace(model) != "" && (provider == "" || provider == prefix) {
		provider, name = prefix, model
	}
	return append(rows, ModelDefinition{Name: name, Provider: provider, Harness: harnessID, Source: source, DefinedIn: path, Aliases: []string{}})
}
