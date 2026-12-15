package harness

import (
	_ "embed"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/mtm-next/internal/configfile"
)

//go:embed inventory.json
var inventoryJSON []byte

// Definition is the discovery projection of one harness declaration or binary.
type Definition struct {
	ID, Name, Label, AliasOf, Executable, Source, DefinedIn string
	DefaultModel, CommandModel                              string
	Installed, Configured, Disabled                         bool
	ProcessStatus, CatalogStatus                            string
}

type discoveryConfig struct {
	Name, Label, AliasOf, DefaultModel, ModelFlag string
	Command                                       []string
	Disabled                                      bool
}

type discoveryConfigs map[string]discoveryConfig

func (c *discoveryConfigs) UnmarshalJSON(raw []byte) error {
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		var entries []discoveryConfig
		if err := json.Unmarshal(raw, &entries); err != nil {
			return err
		}
		*c = make(discoveryConfigs, len(entries))
		for _, entry := range entries {
			if id := normalizeID(entry.Name); id != "" {
				(*c)[id] = entry
			}
		}
		return nil
	}
	var entries map[string]discoveryConfig
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	*c = entries
	return nil
}

func discoveryFile(path string) discoveryConfigs {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 4<<20))
	if err != nil {
		return nil
	}
	clean := configfile.StripJSONC(raw)
	// Only launch identity and model selector fields are decoded.
	if strings.HasPrefix(strings.TrimSpace(string(clean)), "[") {
		var entries discoveryConfigs
		if json.Unmarshal(clean, &entries) == nil {
			return entries
		}
		return nil
	}
	var envelope struct{ Harnesses discoveryConfigs }
	if json.Unmarshal(clean, &envelope) == nil {
		return envelope.Harnesses
	}
	return nil
}

// DiscoverDefinitions preserves each builtin, user, PATH and o-ai occurrence.
func DiscoverDefinitions(userFile, pathEnv string, installed []InstalledHarness) []Definition {
	var candidates map[string]string
	if err := json.Unmarshal(inventoryJSON, &candidates); err != nil {
		panic("invalid embedded harness inventory")
	}
	builtins := DefaultConfigs()
	user := discoveryFile(userFile)
	families := map[string]string{}
	for id, cfg := range builtins {
		families[id] = normalizeID(cfg.AliasOf)
	}
	for key, cfg := range user {
		if alias := normalizeID(cfg.AliasOf); alias != "" {
			families[discoveryID(key, cfg)] = alias
		}
	}
	for bin, family := range candidates {
		if bin != family && families[bin] == "" {
			families[bin] = family
		}
	}
	var out []Definition
	for _, key := range slices.Sorted(maps.Keys(user)) {
		cfg := user[key]
		id := discoveryID(key, cfg)
		if id != "" {
			out = append(out, describeDefinition(id, cfg, "user", userFile, families, pathEnv))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(builtins)) {
		cfg := builtins[key]
		out = append(out, describeDefinition(key, discoveryConfig{
			Name: cfg.Name, Label: cfg.Label, AliasOf: cfg.AliasOf, DefaultModel: cfg.DefaultModel,
			ModelFlag: cfg.ModelFlag, Command: cfg.Command, Disabled: cfg.Disabled,
		}, "builtin", "harness/"+DefaultsFile, families, pathEnv))
	}
	for _, definition := range out {
		if bin := definition.Executable; bin != "" {
			if _, exists := candidates[bin]; !exists {
				candidates[bin] = definition.Name
			}
		}
	}
	for _, bin := range slices.Sorted(maps.Keys(candidates)) {
		for _, executable := range executablePaths(bin, pathEnv) {
			id := filepath.Base(bin)
			name := familyName(candidates[bin], families)
			out = append(out, Definition{ID: id, Name: name, Label: id, AliasOf: families[id],
				Source: "PATH", DefinedIn: executable, Executable: executable, Installed: true})
		}
	}
	for _, row := range installed {
		if id := normalizeID(row.ID); id != "" {
			out = append(out, Definition{ID: id, Name: familyName(id, families), Label: id, AliasOf: families[id],
				Source: "o-ai", DefinedIn: "ai.harness:" + id, Executable: row.Executable,
				Installed: row.Installed, Configured: row.Configured, ProcessStatus: row.ProcessStatus, CatalogStatus: row.CatalogStatus})
		}
	}
	return out
}

func discoveryID(key string, cfg discoveryConfig) string {
	if id := normalizeID(cfg.Name); id != "" {
		return id
	}
	return normalizeID(key)
}

func describeDefinition(id string, cfg discoveryConfig, source, path string, families map[string]string, pathEnv string) Definition {
	def := Definition{ID: id, Name: familyName(id, families), Label: cfg.Label, AliasOf: cfg.AliasOf,
		Source: source, DefinedIn: path, DefaultModel: cfg.DefaultModel,
		CommandModel: commandModel(cfg.Command, cfg.ModelFlag), Configured: source == "user", Disabled: cfg.Disabled}
	if def.Label == "" {
		def.Label = id
	}
	if len(cfg.Command) > 0 {
		def.Executable = cfg.Command[0]
		def.Installed = len(executablePaths(def.Executable, pathEnv)) > 0
	}
	return def
}

func familyName(id string, aliases map[string]string) string {
	seen := map[string]bool{}
	for aliases[id] != "" && !seen[id] {
		seen[id] = true
		id = aliases[id]
	}
	return id
}

func executablePaths(bin, pathEnv string) []string {
	if rest, ok := strings.CutPrefix(bin, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		bin = filepath.Join(home, rest)
	}
	if strings.ContainsRune(bin, os.PathSeparator) {
		if path, err := filepath.Abs(bin); err == nil && isExecutable(path) {
			return []string{path}
		}
		return nil
	}
	seen := map[string]bool{}
	var paths []string
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			dir = "."
		}
		path, err := filepath.Abs(filepath.Join(dir, bin))
		if err == nil && !seen[path] && isExecutable(path) {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	return paths
}

func isExecutable(path string) bool {
	_, err := exec.LookPath(path)
	return err == nil
}

func commandModel(command []string, flag string) string {
	for i := 1; i < len(command); i++ {
		word := command[i]
		if word == "--" {
			break
		}
		key, value, assigned := strings.Cut(word, "=")
		if key != "--model" && key != "-m" && (flag == "" || key != flag) {
			continue
		}
		if !assigned && i+1 < len(command) {
			value = command[i+1]
		}
		if value != "" && !strings.HasPrefix(value, "-") {
			return value
		}
	}
	return ""
}
