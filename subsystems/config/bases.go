package config

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/defaults/reference"
	"ofam.dev/mtm-next/defaults/routes"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// baseLayers are the readers of the built-in data a kind's "base" names:
// each answers its records as plain property maps.
var baseLayers = map[string]func() ([]values.Map, error){
	"data.nouns":          nounBase,
	"config.kinds":        configKindBase,
	"filesystem.handlers": func() ([]values.Map, error) { return decodeJSONRecords(filesystem.DefaultHandlers()) },
	"ui.pages":            func() ([]values.Map, error) { return fileRecords(ui.PageFiles(), "*.json") },
	"records.hierarchy":   hierarchyBase,
	"catalog.verbs":       verbBase,
	"catalog.bindings":    bindingBase,
	"defaults.routes":     func() ([]values.Map, error) { return fileRecords(routes.Files, "*.json") },
	"config.templates":    func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/templates.json") },
	"config.views":        func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/views.json") },
	"config.scopes":       func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/scopes.json") },
	"config.routes":       func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/routes.json") },
	"config.themes":       func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/themes.json") },
	"config.settings":     func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/settings.json") },
}

// embeddedLayers contains only built-in data. Each engine copies its rows
// before layering user bundles and overrides on top.
var embeddedLayers = sync.OnceValues(loadEmbeddedLayers)

func loadEmbeddedLayers() (map[string]*KindTable, error) {
	specs, err := readKindSpecs()
	if err != nil {
		return nil, err
	}
	tables := make(map[string]*KindTable, len(specs))
	for _, spec := range specs {
		table, err := newKindTable(spec)
		if err != nil {
			return nil, err
		}
		tables[spec.Kind] = table
	}
	bundles, err := readBundles(kindFiles, "defaults/nouns/*.json", tables)
	if err != nil {
		return nil, err
	}
	for kind, table := range tables {
		table.Lay(bundles[kind])
	}
	return tables, nil
}

func copyBase(table *KindTable, spec kindSpec) *KindTable {
	base := make(map[string]values.Map, len(table.base))
	for id, row := range table.base {
		base[id] = values.CopyJSONMap(row)
	}
	return &KindTable{spec: spec, base: base, order: slices.Clone(table.order)}
}

func baseLayer(name string) ([]values.Map, error) {
	if file, ok := strings.CutPrefix(name, "defaults.reference/"); ok {
		return fileRecords(reference.Files, file)
	}
	if file, ok := strings.CutPrefix(name, "config.defaults/"); ok {
		return fileRecords(kindFiles, "defaults/"+file)
	}
	read, ok := baseLayers[name]
	if !ok {
		return nil, fmt.Errorf("no base layer %q", name)
	}
	return read()
}

// asMaps gives each row its JSON form: every property it has, as a map.
func asMaps[T any](rows []T) ([]values.Map, error) {
	b, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	var out []values.Map
	return out, json.Unmarshal(b, &out)
}

func nounBase() ([]values.Map, error) {
	schemas, err := data.EmbeddedSchemas()
	if err != nil {
		return nil, err
	}
	return asMaps(schemas)
}

func configKindBase() ([]values.Map, error) {
	specs, err := readKindSpecs()
	if err != nil {
		return nil, err
	}
	schemas := make([]values.Schema, 0, len(specs))
	for _, spec := range specs {
		schemas = append(schemas, spec.Schema)
	}
	rows, err := asMaps(schemas)
	if err != nil {
		return nil, err
	}
	for i, spec := range specs {
		if spec.ReferenceDiscovery != nil {
			body, err := json.Marshal(spec.ReferenceDiscovery)
			if err != nil {
				return nil, err
			}
			var declaration values.Map
			if err := json.Unmarshal(body, &declaration); err != nil {
				return nil, err
			}
			rows[i]["referenceDiscovery"] = declaration
		}
	}
	return rows, nil
}

// hierarchyBase reads each noun's parent, refs and paths.
func hierarchyBase() ([]values.Map, error) {
	var out []values.Map
	return out, json.Unmarshal(records.DefaultHierarchy(), &out)
}

func verbBase() ([]values.Map, error) {
	verbs, err := catalog.DefaultVerbs()
	if err != nil {
		return nil, err
	}
	return asMaps(verbs)
}

// bindingBase gives each default rule the id the catalog knows it by.
func bindingBase() ([]values.Map, error) {
	rules, err := catalog.DefaultBindings()
	if err != nil {
		return nil, err
	}
	rows, err := asMaps(rules)
	for i, rule := range rules {
		if err == nil {
			rows[i]["id"] = catalog.RuleID(rule)
		}
	}
	return rows, err
}

// fileRecords reads the files of fsys matching pattern: each a JSON array
// of records or one record.
func fileRecords(fsys fs.FS, pattern string) ([]values.Map, error) {
	names, err := fs.Glob(fsys, pattern)
	if err != nil {
		return nil, err
	}
	var out []values.Map
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		rows, err := decodeJSONRecords(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, rows...)
	}
	return out, nil
}

func decodeJSONRecords(b []byte) ([]values.Map, error) {
	var rows []values.Map
	if json.Unmarshal(b, &rows) == nil {
		return rows, nil
	}
	var row values.Map
	if err := json.Unmarshal(b, &row); err != nil {
		return nil, err
	}
	return []values.Map{row}, nil
}
