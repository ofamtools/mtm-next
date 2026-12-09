package extensions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// Manifest is the declarative descriptor an extension supplies either in
// <configDir>/extensions/<name>/extension.json or as the stdout of
// `<tool> capabilities --json`.
type Manifest struct {
	Name         string       `json:"name,omitempty"`
	Summary      string       `json:"summary,omitempty"`
	Version      string       `json:"version,omitempty"`
	Binary       string       `json:"binary,omitempty"`
	InstallPkg   string       `json:"installPkg,omitempty"`
	Category     string       `json:"category,omitempty"`
	Capabilities []string     `json:"capabilities,omitempty"`
	Commands     []string     `json:"commands,omitempty"`
	PagesDir     string       `json:"pagesDir,omitempty"`
	BundleDir    string       `json:"bundleDir,omitempty"`
	Pages        []values.Map `json:"pages,omitempty"`
	Nouns        []values.Map `json:"nouns,omitempty"`
	Verbs        []values.Map `json:"verbs,omitempty"`
	Bindings     []values.Map `json:"bindings,omitempty"`
	Routes       []values.Map `json:"routes,omitempty"`
	Settings     []values.Map `json:"settings,omitempty"`
	Themes       []values.Map `json:"themes,omitempty"`
	Handlers     []values.Map `json:"handlers,omitempty"`
}

// Bundle is one loaded declarative extension bundle: metadata plus normalized
// config contribution records.
type Bundle struct {
	Name         string
	Dir          string
	Binary       string
	Summary      string
	Version      string
	InstallPkg   string
	Category     string
	Capabilities []string
	Commands     []string
	Contribution values.ConfigContribution
}

type kindFileSpec struct {
	kind    string
	file    string
	dir     string
	idField string
}

var bundleFiles = [...]kindFileSpec{
	{kind: "noun", dir: "nouns", idField: "kind"},
	{kind: "page", dir: "pages", idField: "id"},
	{kind: "verb", file: "verbs.json", idField: "id"},
	{kind: "binding", file: "bindings.json", idField: "id"},
	{kind: "route", file: "routes.json", idField: "path"},
	{kind: "setting", file: "settings.json", idField: "key"},
	{kind: "theme", file: "themes.json", idField: "name"},
	{kind: "handler", file: "handlers.json", idField: "id"},
}

// LoadBundlesDir loads every declarative extension bundle directory directly
// under root (e.g. <configDir>/extensions/<name>/), sorted by directory name.
// A missing root returns nil, nil.
func LoadBundlesDir(root string) ([]Bundle, error) {
	if root == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("extensions: read %s: %w", root, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	bundles := make([]Bundle, 0, len(names))
	for _, name := range names {
		bundle, err := LoadBundleDir(filepath.Join(root, name))
		if err != nil {
			return nil, err
		}
		bundles = append(bundles, bundle)
	}
	return bundles, nil
}

// LoadBundleDir loads one declarative extension bundle directory containing an
// optional extension.json manifest and any standard config files/subdirectories.
func LoadBundleDir(dir string) (Bundle, error) {
	return loadBundleDirVisited(dir, map[string]bool{})
}

func loadBundleDirVisited(dir string, visited map[string]bool) (Bundle, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Bundle{}, fmt.Errorf("extensions: %s: %w", dir, err)
	}
	if visited[abs] {
		return Bundle{}, nil
	}
	visited[abs] = true

	var manifest Manifest
	manifestPath := filepath.Join(abs, "extension.json")
	if raw, err := os.ReadFile(manifestPath); err == nil {
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return Bundle{}, fmt.Errorf("extensions: %s: %w", manifestPath, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Bundle{}, fmt.Errorf("extensions: %s: %w", manifestPath, err)
	}

	name := strings.TrimSpace(manifest.Name)
	if name == "" {
		name = filepath.Base(abs)
	}

	records := map[string][]values.Map{}
	if manifest.BundleDir != "" {
		subDir := resolveRelative(abs, manifest.BundleDir)
		nested, err := loadBundleDirVisited(subDir, visited)
		if err != nil {
			return Bundle{}, err
		}
		mergeRecords(records, nested.Contribution.Records)
	}

	for _, spec := range bundleFiles {
		var rows []values.Map
		var readErr error
		if spec.dir != "" {
			rows, readErr = readDirJSONRecords(filepath.Join(abs, spec.dir), spec.idField)
		} else {
			rows, readErr = readOptionalJSONRecords(filepath.Join(abs, spec.file))
		}
		if readErr != nil {
			return Bundle{}, readErr
		}
		if len(rows) > 0 {
			records[spec.kind] = append(records[spec.kind], rows...)
		}
	}

	if manifest.PagesDir != "" {
		pagesDir := resolveRelative(abs, manifest.PagesDir)
		defaultPages := filepath.Join(abs, "pages")
		if filepath.Clean(pagesDir) != filepath.Clean(defaultPages) {
			rows, err := readDirJSONRecords(pagesDir, "id")
			if err != nil {
				return Bundle{}, err
			}
			if len(rows) > 0 {
				records["page"] = append(records["page"], rows...)
			}
		}
	}

	appendInlineManifestRecords(records, manifest)

	return Bundle{
		Name:         name,
		Dir:          abs,
		Binary:       manifest.Binary,
		Summary:      manifest.Summary,
		Version:      manifest.Version,
		InstallPkg:   manifest.InstallPkg,
		Category:     manifest.Category,
		Capabilities: slices.Clone(manifest.Capabilities),
		Commands:     slices.Clone(manifest.Commands),
		Contribution: values.ConfigContribution{Name: name, Records: records}.Clone(),
	}, nil
}

// ParseManifest decodes a `capabilities --json` (or standalone manifest) payload
// and resolves any referenced bundleDir or pagesDir relative to baseDir.
func ParseManifest(raw []byte, fallbackName, baseDir string) (Bundle, error) {
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Bundle{}, err
	}
	name := strings.TrimSpace(manifest.Name)
	if name == "" {
		name = fallbackName
	}

	records := map[string][]values.Map{}
	var loadErrs []error

	if manifest.BundleDir != "" {
		subDir := resolveRelative(baseDir, manifest.BundleDir)
		nested, err := loadBundleDirVisited(subDir, map[string]bool{})
		if err != nil {
			loadErrs = append(loadErrs, err)
		} else {
			mergeRecords(records, nested.Contribution.Records)
		}
	}
	if manifest.PagesDir != "" {
		pagesDir := resolveRelative(baseDir, manifest.PagesDir)
		rows, err := readDirJSONRecords(pagesDir, "id")
		if err != nil {
			loadErrs = append(loadErrs, err)
		} else if len(rows) > 0 {
			records["page"] = append(records["page"], rows...)
		}
	}

	appendInlineManifestRecords(records, manifest)

	return Bundle{
		Name:         name,
		Dir:          baseDir,
		Binary:       manifest.Binary,
		Summary:      manifest.Summary,
		Version:      manifest.Version,
		InstallPkg:   manifest.InstallPkg,
		Category:     manifest.Category,
		Capabilities: slices.Clone(manifest.Capabilities),
		Commands:     slices.Clone(manifest.Commands),
		Contribution: values.ConfigContribution{Name: name, Records: records}.Clone(),
	}, errors.Join(loadErrs...)
}

func appendInlineManifestRecords(records map[string][]values.Map, m Manifest) {
	inline := []struct {
		kind string
		rows []values.Map
	}{
		{kind: "noun", rows: m.Nouns},
		{kind: "page", rows: m.Pages},
		{kind: "verb", rows: m.Verbs},
		{kind: "binding", rows: m.Bindings},
		{kind: "route", rows: m.Routes},
		{kind: "setting", rows: m.Settings},
		{kind: "theme", rows: m.Themes},
		{kind: "handler", rows: m.Handlers},
	}
	for _, entry := range inline {
		for _, row := range entry.rows {
			if len(row) > 0 {
				records[entry.kind] = append(records[entry.kind], values.CopyJSONMap(row))
			}
		}
	}
}

func mergeRecords(dst, src map[string][]values.Map) {
	for kind, rows := range src {
		for _, row := range rows {
			dst[kind] = append(dst[kind], values.CopyJSONMap(row))
		}
	}
}

func resolveRelative(baseDir, target string) string {
	if filepath.IsAbs(target) || baseDir == "" {
		return target
	}
	return filepath.Join(baseDir, target)
}

func readDirJSONRecords(dir, idField string) ([]values.Map, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("extensions: read %s: %w", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	var out []values.Map
	for _, name := range names {
		path := filepath.Join(dir, name)
		rows, err := readJSONRecords(path)
		if err != nil {
			return nil, err
		}
		if len(rows) == 1 && idField != "" {
			if id, _ := rows[0][idField].(string); id == "" {
				rows[0][idField] = strings.TrimSuffix(name, ".json")
			}
		}
		out = append(out, rows...)
	}
	return out, nil
}

func readOptionalJSONRecords(path string) ([]values.Map, error) {
	rows, err := readJSONRecords(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return rows, err
}

func readJSONRecords(path string) ([]values.Map, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list []values.Map
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var single values.Map
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, fmt.Errorf("extensions: %s: %w", path, err)
	}
	if single == nil {
		return nil, nil
	}
	return []values.Map{single}, nil
}
