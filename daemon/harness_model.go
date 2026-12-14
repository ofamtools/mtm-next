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
		return launchModelName(store, model)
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

func launchModelName(store *data.Store, selector string) (string, error) {
	if store == nil {
		return selector, nil
	}
	id, typed := strings.CutPrefix(selector, "model:")
	record, err := store.GetCurrent(core.Ref{Kind: "model", ID: id})
	if err == nil {
		return modelName(*record)
	}
	if typed || !errors.Is(err, data.ErrNotFound) {
		return "", fmt.Errorf("model %q: %w", id, err)
	}
	// Model names and the harness's own selectors are passed through verbatim.
	return selector, nil
}

func modelName(record data.Record) (string, error) {
	name := strings.TrimSpace(record.Text("name"))
	if name == "" {
		return "", fmt.Errorf("model %q has no name", record.ID)
	}
	return name, nil
}
