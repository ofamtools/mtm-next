package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// SourceInfo summarizes one config kind's built-in defaults and user override layer.
type SourceInfo struct {
	Kind          string `json:"kind"`
	Description   string `json:"description,omitempty"`
	DefaultCount  int    `json:"defaultCount"`
	OverrideCount int    `json:"overrideCount"`
	UserPath      string `json:"userPath,omitempty"`
	DropInDir     string `json:"dropInDir,omitempty"`
	UserExists    bool   `json:"userExists"`
}

var configKindAliases = map[string]string{
	"settings":    "setting",
	"bindings":    "binding",
	"themes":      "theme",
	"verbs":       "verb",
	"pages":       "page",
	"routes":      "route",
	"nouns":       "noun",
	"schemas":     "noun",
	"views":       "view",
	"templates":   "template",
	"scopes":      "scope",
	"handlers":    "handler",
	"hierarchies": "hierarchy",
}

func (e *engine) normalizeConfigKind(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	if alias, ok := configKindAliases[k]; ok {
		return alias
	}
	return k
}

// Defaults returns the built-in default rows for kind, or all kinds when kind
// is empty or "all".
func (e *engine) Defaults(kind string) (any, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	k := e.normalizeConfigKind(kind)
	if k == "" || k == "all" {
		out := make(values.Map, len(e.kinds))
		for _, name := range e.kinds {
			out[name] = tableBaseRows(e.tables[name])
		}
		return out, nil
	}
	table, ok := e.tables[k]
	if !ok {
		return nil, fmt.Errorf("unknown config kind %q", kind)
	}
	return tableBaseRows(table), nil
}

func tableBaseRows(table *KindTable) []values.Map {
	rows := make([]values.Map, 0, len(table.order))
	for _, id := range table.order {
		if row, ok := table.base[id]; ok {
			rows = append(rows, values.CopyJSONMap(row))
		}
	}
	return rows
}

// Sources lists every config kind's default count, user path, and override count.
func (e *engine) Sources() []SourceInfo {
	e.mu.RLock()
	defer e.mu.RUnlock()

	dir := e.Dir()
	out := make([]SourceInfo, 0, len(e.kinds))
	for _, kind := range e.kinds {
		table := e.tables[kind]
		info := SourceInfo{
			Kind:          kind,
			Description:   table.spec.Schema.Title,
			DefaultCount:  len(table.base),
			OverrideCount: len(table.overrides),
		}
		if dir != "" {
			if table.spec.File != "" {
				info.UserPath = filepath.Join(dir, table.spec.File)
				if _, err := os.Stat(info.UserPath); err == nil {
					info.UserExists = true
				}
			}
			if table.spec.Dir != "" {
				info.DropInDir = filepath.Join(dir, table.spec.Dir)
				if entries, err := os.ReadDir(info.DropInDir); err == nil && len(entries) > 0 {
					info.UserExists = true
				}
			}
		}
		out = append(out, info)
	}
	return out
}
