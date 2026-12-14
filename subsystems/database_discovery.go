package subsystems

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

const databaseKind = "database"

// WithDatabasePath identifies the database file used by this prototype.
func WithDatabasePath(path string) PrototypeOption {
	return func(opts *prototypeOptions) { opts.databasePath = path }
}

func (p *Prototype) serveDatabases(reader *peerReader, path string) {
	home, _ := os.UserHomeDir()
	source := &databaseReader{home: home, active: path, settings: p.settings, store: p.store}
	p.records.Serve(source, databaseKind)
	reader.serve(p.records.Reader(), source, databaseKind)
}

type databaseReader struct {
	home, active string
	settings     values.SettingsReader
	store        *data.Store
	discovered   atomic.Pointer[databaseDiscovery]
	revision     atomic.Int64
	nextProbe    atomic.Int64
}

type databaseDiscovery struct {
	rows  map[string]values.Record
	files map[string]databaseFileStamp
	stale atomic.Bool
}

type databaseFileStamp struct {
	modified time.Time
	size     int64
	present  bool
}

func (r *databaseReader) discover() ([]records.Database, error) {
	return records.DiscoverDatabases(r.home, r.settings.String("db.path", ""), r.active)
}

func (r *databaseReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	found, err := r.discover()
	if err != nil {
		return values.RecordSet{}, err
	}
	saved, err := r.store.Query(data.Query{Kind: databaseKind, IncludeArchived: true})
	if err != nil {
		return values.RecordSet{}, err
	}
	files := make(map[string]records.Database, len(found))
	for _, db := range found {
		files[db.Path] = db
	}
	entries := make([]values.Record, 0, len(found)+len(saved.Items))
	represented := make(map[string]bool, len(saved.Items))
	for _, item := range saved.Items {
		// Use the source path to retain the same identity after a local edit.
		path := r.absolutePath(data.Text(item.Fields["path"]))
		db, exists := files[path]
		if !exists && path != "" {
			db, _ = records.InspectDatabase(path)
		}
		db.ID, db.Path = item.ID, path
		db.Name = cmp.Or(data.Text(item.Fields["name"]), db.Name)
		if path != "" {
			represented[path] = true
		}
		entries = append(entries, databaseRecord(db))
	}
	for _, db := range found {
		if !represented[db.Path] {
			entries = append(entries, databaseRecord(db))
		}
	}
	snapshot := &databaseDiscovery{
		rows:  make(map[string]values.Record, len(entries)),
		files: map[string]databaseFileStamp{},
	}
	dir := filepath.Join(r.home, ".local", "share", "matomeru")
	snapshot.files[dir] = readDatabaseFileStamp(dir)
	for _, rec := range entries {
		snapshot.rows[rec.Ref().ID] = rec
		path := rec.Field("path").DisplayText()
		if path != "" {
			snapshot.files[path] = readDatabaseFileStamp(path)
			snapshot.files[path+"-wal"] = readDatabaseFileStamp(path + "-wal")
		}
	}
	r.discovered.Store(snapshot)
	return spec.SelectRecords(entries, r), nil
}

func (r *databaseReader) absolutePath(path string) string {
	if path == "" {
		return ""
	}
	if path == "~" {
		path = r.home
	} else if suffix, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(r.home, suffix)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}

func (r *databaseReader) Load(ref values.Ref) (values.Record, error) {
	// A write can ask for its source while a transaction is open. Avoid
	// querying the store to resolve the address.
	var prior values.Record
	if snapshot := r.discovered.Load(); snapshot != nil {
		prior = snapshot.rows[ref.ID]
		if !prior.Ref().IsZero() && !snapshot.stale.Load() {
			return prior, nil
		}
	}
	path := prior.Field("path").DisplayText()
	found, err := r.discover()
	if err != nil {
		return values.Record{}, err
	}
	for _, db := range found {
		if db.Path == path || db.ID == ref.ID {
			if db.ID != ref.ID {
				db.ID, db.Name = ref.ID, prior.Field("name").DisplayText()
			}
			return databaseRecord(db), nil
		}
	}
	if path != "" {
		db, _ := records.InspectDatabase(path)
		db.ID, db.Path, db.Name = ref.ID, path, prior.Field("name").DisplayText()
		return databaseRecord(db), nil
	}
	return values.Record{}, data.ErrNotFound
}

func (*databaseReader) Related(values.Ref, string) ([]values.Record, error) { return nil, nil }
func (*databaseReader) Schema(string) (values.Schema, bool)                 { return values.Schema{}, false }

// Rev uses file stamps so the normal live page refresh notices peer writes
// without opening databases or running metadata queries on every frame.
func (r *databaseReader) Rev() int64 {
	snapshot := r.discovered.Load()
	if snapshot == nil || snapshot.stale.Load() {
		return r.revision.Load()
	}
	now := time.Now()
	next := r.nextProbe.Load()
	if now.UnixNano() < next || !r.nextProbe.CompareAndSwap(next, now.Add(250*time.Millisecond).UnixNano()) {
		return r.revision.Load()
	}
	for path, observed := range snapshot.files {
		if readDatabaseFileStamp(path) != observed && snapshot.stale.CompareAndSwap(false, true) {
			return r.revision.Add(1)
		}
	}
	return r.revision.Load()
}

func readDatabaseFileStamp(path string) databaseFileStamp {
	if info, err := os.Stat(path); err == nil {
		return databaseFileStamp{modified: info.ModTime(), size: info.Size(), present: true}
	}
	return databaseFileStamp{}
}

func databaseRecord(db records.Database) values.Record {
	return values.NewRecord(values.Ref{Kind: databaseKind, ID: db.ID}, values.Schema{}, values.Map{
		"name": db.Name, "path": db.Path, "role": cmp.Or(db.Role, "custom"),
		"active": db.Active, "exists": db.Exists, "sizeBytes": db.SizeBytes,
		"recordCount": db.RecordCount, "turnCount": db.TurnCount,
		"latestChangeSet": db.LatestChangeSet, "latestUpdatedAt": db.LatestUpdatedAt,
		"modifiedAt": db.ModifiedAt, "syncStatus": db.SyncStatus,
	}, nil, nil)
}
