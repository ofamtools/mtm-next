package config

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

// readLayers stages the built-in, extension, bundled, and separate file layers
// before publishing any of them. Rebuilding the defaults removes rows from
// bundles or extensions that were edited or deleted since the previous read.
func (s *engine) readLayers() error {
	return s.readLayersWith(s.contributions, false)
}

func (s *engine) readLayersWith(contribs []values.ConfigContribution, keepInMemory bool) error {
	base, err := embeddedLayers()
	if err != nil {
		return err
	}

	overridesByKind := make(map[string]map[string]values.Map, len(s.kinds))
	for _, kind := range s.kinds {
		spec := s.tables[kind].specForFiles()
		if keepInMemory && s.Dir() == "" {
			cur := s.tables[kind].overrides
			copied := make(map[string]values.Map, len(cur))
			for id, row := range cur {
				copied[id] = values.CopyJSONMap(row)
			}
			overridesByKind[kind] = copied
			continue
		}
		overrides, err := s.files.ReadOverrides(spec)
		if err != nil {
			return err
		}
		overridesByKind[kind] = overrides
	}

	var extRows map[string][]values.Map
	if effectiveBoolSetting(base["setting"], overridesByKind["setting"], "extensions.enabled", true) {
		var combined []values.ConfigContribution
		combined = append(combined, contribs...)
		if dir := s.Dir(); dir != "" {
			extBundles, err := extensions.LoadBundlesDir(filepath.Join(dir, "extensions"))
			if err != nil {
				return err
			}
			for _, b := range extBundles {
				if !b.Contribution.Empty() {
					combined = append(combined, b.Contribution)
				}
			}
		}
		if len(combined) > 0 {
			extRows, err = normalizeContributions(combined, s.tables)
			if err != nil {
				return err
			}
		}
	}

	var bundles map[string][]values.Map
	if dir := s.Dir(); dir != "" {
		bundles, err = readBundles(os.DirFS(dir), "nouns/*.json", s.tables)
		if err != nil {
			return err
		}
	}

	staged := make([]*KindTable, 0, len(s.kinds))
	for _, kind := range s.kinds {
		spec := s.tables[kind].specForFiles()
		next := copyBase(base[kind], spec)
		next.Lay(extRows[kind])
		next.Lay(bundles[kind])
		next.ReplaceOverrides(overridesByKind[kind])
		if kind == "binding" {
			next.OrderOverridesLast()
		}
		staged = append(staged, next)
	}
	for _, next := range staged {
		s.tables[next.Kind()].ReplaceFrom(next)
	}
	s.refreshDiscovered()
	return nil
}

func effectiveBoolSetting(baseTable *KindTable, overrides map[string]values.Map, key string, fallback bool) bool {
	if over, ok := overrides[key]; ok {
		if v, exists := over["value"]; exists {
			return values.Args{"v": v}.Bool("v", fallback)
		}
	}
	if baseTable != nil {
		if row, ok := baseTable.base[key]; ok {
			if v, exists := row["value"]; exists {
				return values.Args{"v": v}.Bool("v", fallback)
			}
		}
	}
	return fallback
}

func normalizeContributions(contribs []values.ConfigContribution, tables map[string]*KindTable) (map[string][]values.Map, error) {
	rows := map[string][]values.Map{}
	for _, contrib := range contribs {
		sourceName := contrib.Name
		if sourceName == "" {
			sourceName = "extension"
		}
		for i, nounRow := range contrib.Records["noun"] {
			noun := values.CopyJSONMap(nounRow)
			if err := expandNounMap(fmt.Sprintf("%s:nouns[%d]", sourceName, i), noun, tables, rows); err != nil {
				return nil, err
			}
		}
		for kind, list := range contrib.Records {
			if kind == "noun" {
				continue
			}
			table, ok := tables[kind]
			if !ok {
				continue
			}
			spec := table.specForFiles()
			for i, entry := range list {
				row := values.CopyJSONMap(entry)
				if kind == "verb" {
					nounKind := values.Args(row).String("nounKind", "")
					method := values.Args(row).String("method", "")
					if nounKind != "" && method != "" {
						setFallback(row, "id", nounKind+"."+method)
					}
				}
				if fileRecordID(spec, row) == "" {
					return nil, fmt.Errorf("config: %s: %s[%d] needs its %s", sourceName, kind, i, spec.IDField)
				}
				rows[kind] = append(rows[kind], row)
			}
		}
	}
	return rows, nil
}

type bundleSection struct {
	property string
	kind     string
	scope    string
}

var bundleSections = [...]bundleSection{
	{property: "verbs", kind: "verb"},
	{property: "bindings", kind: "binding", scope: "nounKind"},
	{property: "pages", kind: "page"},
	{property: "routes", kind: "route", scope: "subjectKind"},
}

// readBundles decodes noun bundles into ordinary config records.
func readBundles(source fs.FS, pattern string, tables map[string]*KindTable) (map[string][]values.Map, error) {
	rows := map[string][]values.Map{}
	names, err := fs.Glob(source, pattern)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	for _, name := range names {
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, fmt.Errorf("config: %w", err)
		}
		if err := readNounBundle(name, b, tables, rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func readNounBundle(name string, b []byte, tables map[string]*KindTable, rows map[string][]values.Map) error {
	var noun values.Map
	if err := json.Unmarshal(b, &noun); err != nil {
		return fmt.Errorf("config: %s: %w", name, err)
	}
	if noun == nil {
		return fmt.Errorf("config: %s: expected a noun object", name)
	}
	setFallback(noun, "kind", strings.TrimSuffix(path.Base(name), ".json"))
	return expandNounMap(name, noun, tables, rows)
}

func expandNounMap(name string, noun values.Map, tables map[string]*KindTable, rows map[string][]values.Map) error {
	kind := values.Args(noun).String("kind", "")
	if kind == "" {
		return fmt.Errorf("config: %s: noun needs its kind", name)
	}

	for _, section := range bundleSections {
		entries := noun[section.property]
		delete(noun, section.property)
		if entries == nil {
			continue
		}
		list, ok := entries.([]any)
		if !ok {
			return fmt.Errorf("config: %s: %s must be an array", name, section.property)
		}
		for i, entry := range list {
			row, ok := entry.(values.Map)
			if !ok {
				return fmt.Errorf("config: %s: %s[%d] must be an object", name, section.property, i)
			}
			if section.scope != "" {
				setFallback(row, section.scope, kind)
			}
			if section.kind == "verb" {
				if method := values.Args(row).String("method", ""); method != "" {
					setFallback(row, "id", kind+"."+method)
				}
			}
			spec := tables[section.kind].specForFiles()
			if fileRecordID(spec, row) == "" {
				return fmt.Errorf("config: %s: %s[%d] needs its %s", name, section.property, i, spec.IDField)
			}
			rows[section.kind] = append(rows[section.kind], row)
		}
	}

	theme := noun["theme"]
	delete(noun, "theme")
	if theme != nil {
		row, ok := theme.(values.Map)
		if !ok {
			return fmt.Errorf("config: %s: theme must be an object", name)
		}
		setFallback(row, "name", kind)
		rows["theme"] = append(rows["theme"], row)
	}
	rows["noun"] = append(rows["noun"], noun)
	return nil
}

func setFallback(row values.Map, field, fallback string) string {
	if value := values.Args(row).String(field, ""); value != "" {
		return value
	}
	row[field] = fallback
	return fallback
}

// fileRecordID uses the same default identity as the catalog for a binding
// described by its key slot. This also lets a separate override name only
// the slot and the property it changes, such as unbind.
func fileRecordID(spec kindSpec, row values.Map) string {
	if id := recordID(spec, row); id != "" || spec.Kind != "binding" {
		return id
	}
	a := values.Args(row)
	rule := values.BindingRule{
		NounKind:  a.String("nounKind", ""),
		Mode:      a.String("mode", ""),
		Keys:      a.Strings("keys"),
		KeysFrom:  a.String("keysFrom", ""),
		Class:     a.String("class", ""),
		Capture:   a.Bool("capture", false),
		IfSetting: a.String("ifSetting", ""),
		When:      a.String("when", ""),
	}
	if rule.NounKind == "" || (len(rule.Keys) == 0 && rule.Class == "" && rule.KeysFrom == "") {
		return ""
	}
	id := catalog.RuleID(rule)
	row[spec.IDField] = id
	return id
}
