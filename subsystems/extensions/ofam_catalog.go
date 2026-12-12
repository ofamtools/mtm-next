package extensions

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/build"
	"os"
	"path/filepath"
	"slices"
	"sync"

	extext "ofam.dev/mtm-next/ext/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

const ToolKind = "ofam.tool"

// InstallResult is the public result of installing a catalog tool.
type InstallResult = extext.InstallResult

// CatalogEntry is installable tool data; Name is the executable Go installs.
type CatalogEntry struct {
	Name     string `json:"name"`
	Package  string `json:"package"`
	Summary  string `json:"summary"`
	Category string `json:"category"`
}

//go:embed ofam_catalog.json
var catalogJSON []byte

var embeddedCatalog = sync.OnceValue(func() []CatalogEntry {
	var entries []CatalogEntry
	if err := json.Unmarshal(catalogJSON, &entries); err != nil {
		panic(err)
	}
	return entries
})

// Catalog returns independent embedded catalog data, or the host's supplied catalog.
func (x *Extensions) Catalog() []CatalogEntry { return x.engine.catalog() }

func (e *engine) catalog() []CatalogEntry {
	if e.opts.Catalog != nil {
		return slices.Clone(e.opts.Catalog)
	}
	return slices.Clone(embeddedCatalog())
}

// OFAMReader presents live catalog records through the ordinary editable record store.
func (x *Extensions) OFAMReader() values.GraphReader {
	return catalogReader{GraphReader: x.engine.reader, extensions: x.engine}
}

type catalogReader struct {
	values.GraphReader
	extensions *engine
}

func (r catalogReader) EntityCache() *values.EntityCache { return values.EntityCacheOf(r.GraphReader) }
func (r catalogReader) DependencyIndex() *values.DependencyIndex {
	return values.DependencyIndexOf(r.GraphReader)
}

func (r catalogReader) Load(ref values.Ref) (values.Record, error) {
	if err := r.extensions.ensureTools(); err != nil {
		return values.Record{}, err
	}
	return r.GraphReader.Load(ref)
}
func (r catalogReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if err := r.extensions.ensureTools(); err != nil {
		return values.RecordSet{}, err
	}
	return r.GraphReader.Query(spec)
}
func (r catalogReader) Related(ref values.Ref, kind string) ([]values.Record, error) {
	if err := r.extensions.ensureTools(); err != nil {
		return nil, err
	}
	return r.GraphReader.Related(ref, kind)
}
func (e *engine) ensureTools() error {
	e.toolScan.Lock()
	defer e.toolScan.Unlock()
	if e.toolsReady {
		return nil
	}
	return e.discoverTools()
}

// DiscoverOFAM rescans executables and updates binary/status while preserving edited metadata.
func (x *Extensions) DiscoverOFAM() error { return x.engine.discoverOFAM() }

func (e *engine) discoverOFAM() error {
	e.toolScan.Lock()
	defer e.toolScan.Unlock()
	return e.discoverTools()
}
func (e *engine) discoverTools() error {
	if e.reader == nil || e.writer == nil || e.creator == nil {
		return fmt.Errorf("extensions: tool records are not configured")
	}
	existing, err := e.reader.Query(values.QuerySpec{Kind: ToolKind, IncludeArchived: true})
	if err != nil {
		return err
	}
	byName := map[string]values.Record{}
	for _, rec := range existing.Items() {
		byName[rec.Field("name").DisplayText()] = rec
	}
	entries := map[string]CatalogEntry{}
	for _, entry := range e.catalog() {
		entries[entry.Name] = entry
	}
	dirs := e.toolDirs()
	for _, bin := range extext.DiscoverTools(dirs) {
		name := filepath.Base(bin)
		if _, ok := entries[name]; !ok {
			entries[name] = CatalogEntry{Name: name, Category: "optional"}
		}
	}
	for name := range byName {
		if _, ok := entries[name]; !ok {
			entries[name] = CatalogEntry{Name: name, Category: "optional"}
		}
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		entry := entries[name]
		binary := extext.FindBinary(name, dirs, !e.opts.DisablePATH)
		status := "available"
		if binary != "" {
			status = "installed"
		}
		rec, found := byName[name]
		if found {
			changes := values.Map{}
			for key, value := range map[string]string{"binary": binary, "installStatus": status} {
				if rec.Field(key).DisplayText() != value {
					changes[key] = value
				}
			}
			if len(changes) > 0 {
				if _, err := e.writer.Patch(rec.Ref(), changes); err != nil {
					return err
				}
			}
		} else {
			_, err := e.creator.Create(ToolKind, values.Map{"name": name, "title": name, "package": entry.Package, "summary": entry.Summary, "category": entry.Category, "binary": binary, "installStatus": status})
			if err != nil {
				return err
			}
		}
	}
	e.toolsReady = true
	return nil
}
func (e *engine) toolDirs() []string {
	dirs := slices.Clone(e.opts.SearchDirs)
	if dirs == nil {
		home, _ := os.UserHomeDir()
		dirs = append(dirs, filepath.Join(home, "bin"))
		goPath := os.Getenv("GOPATH")
		if goPath == "" {
			goPath = build.Default.GOPATH
		}
		for _, root := range filepath.SplitList(goPath) {
			dirs = append(dirs, filepath.Join(root, "bin"))
		}
	}
	if e.opts.BinDir != "" {
		dirs = append([]string{e.opts.BinDir}, dirs...)
	}
	if !e.opts.DisablePATH {
		dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	}
	return dirs
}

// InstallOFAM installs the exact package currently stored on ref. The caller
// supplies cancellation and runs this I/O away from the UI event loop.
func (x *Extensions) InstallOFAM(ctx context.Context, ref values.Ref) (InstallResult, error) {
	return x.engine.installOFAM(ctx, ref)
}

func (e *engine) installOFAM(ctx context.Context, ref values.Ref) (InstallResult, error) {
	if ref.Kind != ToolKind {
		return InstallResult{}, fmt.Errorf("select an OFAM tool")
	}
	if err := e.ensureTools(); err != nil {
		return InstallResult{}, err
	}
	rec, err := e.reader.Load(ref)
	if err != nil {
		return InstallResult{}, err
	}
	pkg := rec.Field("package").DisplayText()
	if pkg == "" {
		return InstallResult{}, fmt.Errorf("no install package for %s; edit its package property", rec.Field("name").DisplayText())
	}
	if err := extext.ValidateInstallPackage(pkg); err != nil {
		return InstallResult{}, err
	}
	install := e.opts.Installer
	if install == nil {
		install = extext.Install
	}
	binDir := e.opts.BinDir
	if binDir == "" {
		home, _ := os.UserHomeDir()
		binDir = filepath.Join(home, "bin")
	}
	result, err := install(ctx, pkg, binDir)
	if err != nil {
		return result, err
	}
	return result, e.discoverOFAM()
}

// QueryChangeSource forwards the store revision already used by this reader.
func (r catalogReader) QueryChangeSource() values.QueryChangeReader {
	return values.QueryChangeSource(r.GraphReader)
}
