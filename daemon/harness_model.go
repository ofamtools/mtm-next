package daemon

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/harness"
	"ofam.dev/ochazuke/core"
)

// ResolveHarnessModelCommand resolves a configured harness's argv and
// environment, using the explicit model selector or the harness default.
// It reads current records on each launch so provider name edits take effect.
func ResolveHarnessModelCommand(store *data.Store, configDir, harnessID, selector string) ([]string, map[string]string, string, error) {
	entry, model, err := resolveHarnessModel(store, configDir, harnessID, selector)
	if err != nil {
		return nil, nil, "", err
	}
	entry = entry.WithModel(model)
	return entry.Command, entry.Env, model, nil
}

func resolveHarnessModel(store *data.Store, configDir, harnessID, selector string) (harness.Entry, string, error) {
	id := strings.ToLower(strings.TrimSpace(harnessID))
	entry, found := harness.ResolveEntry(id, readHarnessConfig(configDir))
	if store != nil && id != "" {
		record, err := store.GetCurrent(core.Ref{Kind: "harness", ID: id})
		switch {
		case err == nil:
			fields := record.MergedFields()
			if value, ok := fields["defaultModel"]; ok {
				fields["defaultModel"] = data.Text(value)
			}
			if !found {
				entry = harness.Entry{ID: id, Name: id, Command: []string{id}}
			}
			entry, err = entry.WithRecordFields(fields)
			if err != nil {
				return entry, "", fmt.Errorf("harness %q: %w", id, err)
			}
		case !errors.Is(err, data.ErrNotFound):
			return entry, "", err
		}
	}
	if len(entry.Command) == 0 {
		return entry, "", nil
	}
	model, err := entry.ResolveModel(selector, func(model string) (string, error) {
		return launchModelName(store, entry, model)
	})
	return entry, model, err
}

func readHarnessConfig(configDir string) harness.FileConfig {
	if configDir != "" {
		if loaded, err := harness.LoadFile(filepath.Join(configDir, "harnesses.json")); err == nil {
			return loaded
		}
	}
	return harness.FileConfig{}
}

func launchModelName(store *data.Store, entry harness.Entry, selector string) (string, error) {
	if store == nil {
		return selector, nil
	}
	id, typed := strings.CutPrefix(selector, "model:")
	record, err := store.GetCurrent(core.Ref{Kind: "model", ID: id})
	if err == nil {
		return modelName(store, entry, *record)
	}
	if typed || !errors.Is(err, data.ErrNotFound) {
		return "", fmt.Errorf("model %q: %w", id, err)
	}
	// Model names and the harness's own selectors are passed through verbatim.
	return selector, nil
}

func modelName(store *data.Store, entry harness.Entry, record data.Record) (string, error) {
	if cli := strings.TrimSpace(record.Text("cliModel")); cli != "" {
		return cli, nil
	}
	name := strings.TrimSpace(record.Text("name"))
	if name != "" && !strings.ContainsAny(name, " \t\r\n") {
		return name, nil
	}
	aliases := modelAliases(record)
	if existing := commandModelArg(entry); existing != "" {
		if strings.EqualFold(existing, record.ID) || containsFold(aliases, existing) {
			return existing, nil
		}
	}
	if seed := seedCLIModel(store, record.ID); seed != "" {
		return seed, nil
	}
	for _, alias := range aliases {
		if !strings.ContainsAny(alias, " \t\r\n") {
			return alias, nil
		}
	}
	if id := strings.TrimSpace(record.ID); id != "" && !strings.ContainsAny(id, " \t\r\n") {
		return id, nil
	}
	if name == "" {
		return "", fmt.Errorf("model %q has no name", record.ID)
	}
	return name, nil
}

func modelAliases(record data.Record) []string {
	raw, ok := record.Value("aliases")
	if !ok {
		return nil
	}
	var out []string
	switch list := raw.(type) {
	case []string:
		for _, item := range list {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
	case []any:
		for _, item := range list {
			if s := strings.TrimSpace(data.Text(item)); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func seedCLIModel(store *data.Store, id string) string {
	if store == nil || store.Registry() == nil {
		return ""
	}
	schema, ok := store.Registry().Get("model")
	if !ok {
		return ""
	}
	for _, seed := range schema.SeedRecords {
		if seed.ID == id {
			if v, ok := seed.Fields["cliModel"]; ok {
				return strings.TrimSpace(data.Text(v))
			}
		}
	}
	return ""
}

func commandModelArg(entry harness.Entry) string {
	flag := strings.TrimSpace(entry.ModelFlag)
	if len(entry.Command) < 2 {
		return ""
	}
	isFlag := func(opt string) bool {
		if flag != "" && opt == flag {
			return true
		}
		return opt == "--model" || opt == "-m"
	}
	rest := entry.Command[1:]
	for len(rest) > 0 && rest[0] != "--" {
		opt, val, assigned := strings.Cut(rest[0], "=")
		if isFlag(opt) {
			if assigned {
				return strings.TrimSpace(val)
			}
			if len(rest) > 1 && !strings.HasPrefix(rest[1], "-") {
				return strings.TrimSpace(rest[1])
			}
		}
		rest = rest[1:]
	}
	return ""
}

func containsFold(items []string, target string) bool {
	for _, item := range items {
		if strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}
