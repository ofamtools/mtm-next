package filesystem

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// Kind is the noun a file or directory reads as.
const Kind = "file"

// dirField is the QuerySpec.Where key naming the directory to list.
const dirField = "dir"

// fileSchemaJSON is the file noun's schema.
//
//go:embed file.json
var fileSchemaJSON []byte

var fileSchema = mustFileSchema()

func mustFileSchema() values.Schema {
	var schema values.Schema
	if err := json.Unmarshal(fileSchemaJSON, &schema); err != nil {
		panic("subsystems/filesystem: file.json: " + err.Error())
	}
	return schema
}

var _ values.GraphReader = (*engine)(nil)

// record is entry as a record of the file noun, with its git status word.
func (e *engine) record(entry Entry, status map[string]string) values.Record {
	kind := "file"
	if entry.IsDir {
		kind = "dir"
	}
	uri := e.recordURI(entry.Path)
	return values.NewRecord(values.Ref{Kind: Kind, ID: filepath.ToSlash(uri)}, fileSchema, values.Map{
		"name": entry.Name, "path": entry.Path, "uri": uri, dirField: parentOf(entry.Path), "directory": filepath.Dir(uri), "type": kind,
		"size": entry.Size, "mode": entry.Mode, "modifiedAt": entry.ModTime.UTC().Format(time.RFC3339),
		"gitStatus": status[entry.Path], "mimeType": MIMEType(uri),
	}, e, nil)
}

// statusByPath is each changed path's status word; empty outside a git
// repository.
func (e *engine) statusByPath() map[string]string {
	entries, _ := e.GitStatus()
	words := make(map[string]string, len(entries))
	for _, entry := range entries {
		words[entry.Path] = entry.Status
	}
	return words
}

// Canonical names a file by its absolute path, so one file is one record
// whatever directory it is read from. A relative ID is read from the root; one
// that leads outside it is left as it is.
func (e *engine) Canonical(ref values.Ref) values.Ref {
	if filepath.IsAbs(ref.ID) {
		return values.Ref{Kind: ref.Kind, ID: filepath.ToSlash(filepath.Clean(ref.ID))}
	}
	if _, abs, err := e.resolve(ref.ID); err == nil {
		return values.Ref{Kind: ref.Kind, ID: filepath.ToSlash(abs)}
	}
	return ref
}

// ListsBy names the Where key that says which directory to list.
func (e *engine) ListsBy() []string { return []string{dirField} }

// Load returns the file ref names, by its absolute path or by one relative to
// the root.
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	if ref.Kind != Kind {
		return values.Record{}, fmt.Errorf("filesystem: load %s: not a %s", ref, Kind)
	}
	entry, err := e.statRecord(ref.ID)
	if err != nil {
		return values.Record{}, err
	}
	entry.Path = e.recordPath(e.recordURI(entry.Path))
	return e.record(entry, e.statusByPath()), nil
}

// Query lists the current directory, or the directory named by
// spec.Where["dir"], then applies the remaining filters and pagination.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Kind != Kind {
		return values.RecordSet{}, fmt.Errorf("filesystem: query %q: not a %s", spec.Kind, Kind)
	}
	dir, showHidden := e.directory()
	if where := values.Args(spec.Where).String(dirField, ""); where != "" {
		var err error
		if dir, err = e.queryDir(where); err != nil {
			return values.RecordSet{}, err
		}
	}
	entries, err := listDir(e.recordPath(dir), dir)
	if err != nil {
		return values.RecordSet{}, err
	}
	status := e.statusByPath()
	recs := make([]values.Record, 0, len(entries))
	for _, entry := range entries {
		if showHidden || !strings.HasPrefix(entry.Name, ".") {
			recs = append(recs, e.record(entry, status))
		}
	}
	items := refine(values.NewRecordSet(recs, e), spec).Items()
	meta := values.Map{"directory": dir}
	if spec.Page == nil {
		return values.NewQueriedRecordSet(items, e, spec).WithMeta(meta), nil
	}
	start := min(spec.Page.Offset(), len(items))
	return values.NewPagedRecordSet(items[start:min(start+spec.Page.MaxSize(), len(items))], e, spec, *spec.Page, len(items)).WithMeta(meta), nil
}

// refine applies spec's Where (but the directory), SortBy and Limit to set.
func refine(set values.RecordSet, spec values.QuerySpec) values.RecordSet {
	if spec.Filter != nil {
		set = set.Filter(*spec.Filter)
	}
	for field, want := range spec.Where {
		if field != dirField {
			set = set.Where(field, want)
		}
	}
	if spec.SortBy != "" {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	return set.Limit(spec.Limit)
}

// Related lists a directory's files when asked for the file kind; files
// have no other relations.
func (e *engine) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	if from.Kind != Kind || targetKind != Kind {
		return nil, nil
	}
	entry, err := e.statRecord(from.ID)
	if err != nil || !entry.IsDir {
		return nil, err
	}
	set, err := e.Query(values.QuerySpec{Kind: Kind, Where: values.Map{dirField: e.recordURI(from.ID)}})
	return set.Items(), err
}

// Schema returns the file noun's schema.
func (e *engine) Schema(kind string) (values.Schema, bool) { return fileSchema, kind == Kind }

// queryDir also accepts the stable absolute directories used for browsing
// outside the starting root. Relative directory queries keep their origin.
func (e *engine) queryDir(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	_, abs, err := e.resolve(path)
	return abs, err
}

func (e *engine) statRecord(path string) (Entry, error) {
	if filepath.IsAbs(path) {
		return statPath(path, path)
	}
	return e.stat(path)
}

func (e *engine) recordPath(abs string) string {
	if rel, err := filepath.Rel(e.rootDir(), abs); err == nil && filepath.IsLocal(rel) {
		if rel == "." {
			return ""
		}
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(abs)
}

func (e *engine) recordURI(path string) string {
	if filepath.IsAbs(path) {
		return filepath.FromSlash(path)
	}
	return filepath.Join(e.rootDir(), filepath.FromSlash(path))
}
