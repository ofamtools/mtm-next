package data

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/ochazuke/core"
)

// Usage tallies: how many records hold a value in each prop of each noun
// (FieldUsage) and how often each action ran and wrote change sets
// (ActionTallies), computed lazily on demand in Go and cached in memory by
// store revision so writes pay zero trigger overhead and repeat reads are O(1).
//
// A prop is held by a record when its fields hold a non-empty value in it,
// when a local override holds one its fields leave empty, when a record
// column holds a value (universal_fields.json), or when a workspace relation
// marks it (pinned, marked). first_at is the earliest creation among the
// records that hold it, last_at the latest update of one that holds it;
// types collects the JSON types its values have.

const tallyDDL = `
CREATE TABLE IF NOT EXISTS action_tallies (
	action      TEXT PRIMARY KEY,
	runs        INTEGER NOT NULL DEFAULT 0,
	last_run    INTEGER,
	change_sets INTEGER NOT NULL DEFAULT 0,
	last_change INTEGER
);
CREATE TABLE IF NOT EXISTS tally_versions (
	name    TEXT PRIMARY KEY,
	version TEXT NOT NULL
);
`

// legacyTriggerNames lists every SQLite trigger created by prior schema
// versions; migrateOnOpen drops all of them so existing on-disk stores have
// zero triggers immediately upon open.
var legacyTriggerNames = []string{
	"prop_tally_records_ins", "prop_tally_records_upd", "prop_tally_records_del",
	"prop_tally_overrides_ins", "prop_tally_overrides_upd", "prop_tally_overrides_del",
	"prop_tally_relations_ins", "prop_tally_relations_upd", "prop_tally_relations_del",
	"action_tally_change_sets_ins",
	"value_tally_records_ins", "value_tally_records_del", "value_tally_records_upd",
	"change_sets_no_update", "change_sets_no_delete",
}

var dropLegacyTriggersSQL = func() string {
	var b strings.Builder
	for _, name := range legacyTriggerNames {
		b.WriteString("DROP TRIGGER IF EXISTS ")
		b.WriteString(name)
		b.WriteString(";\n")
	}
	return b.String()
}()

// tallyRev identifies the exact store revision a cached tally snapshot was
// computed against.
type tallyRev struct {
	writtenRev int64
	latestCS   int64
	gen        uint64
}

type propTallyCache struct {
	mu    sync.RWMutex
	valid bool
	rev   tallyRev
	usage FieldUsage
}

type actionTallyCache struct {
	mu      sync.RWMutex
	valid   bool
	rev     tallyRev
	runRev  uint64
	tallies map[string]ActionTally
}

// tallyVersion identifies the on-demand tally mode in the open schema version.
func tallyVersion() string { return "on-demand-v1" }

// ensureIndexesAndTallies creates the query indexes, one index per reference
// field name (ensureRefIndexes), and the tally metadata tables while dropping
// any legacy SQLite triggers on open.
func (s *Store) ensureIndexesAndTallies() error {
	if err := ensureQueryIndexes(s.db); err != nil {
		return err
	}
	if err := s.ensureRefIndexes(); err != nil {
		return err
	}
	return s.ensureTallies()
}

// refIndexedFields are the reference field names with an index of their own
// (ensureRefIndexes): a Query by such a parent field prefers it.
var refIndexedFields sync.Map

func refFieldIndexed(field string) bool {
	_, ok := refIndexedFields.Load(field)
	return ok
}

func (s *Store) forEachRefIndexField(fn func(name string) error) error {
	seen := map[string]bool{}
	for _, schema := range s.reg.List() {
		for _, f := range schema.Fields {
			if f.Type != core.ParamRef || !plainField(f.Name) || seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			if err := fn(f.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) markRefIndexedFields() {
	_ = s.forEachRefIndexField(func(name string) error {
		refIndexedFields.Store(name, true)
		return nil
	})
}

// ensureRefIndexes creates indexes per declared reference field. The ID
// index serves graph queries, while the text index also covers legacy strings.
func (s *Store) ensureRefIndexes() error {
	return s.forEachRefIndexField(func(name string) error {
		if !indexedParentFields[name] {
			stmt := fmt.Sprintf("CREATE INDEX IF NOT EXISTS idx_records_kind_ref_%[1]s ON records (kind, json_extract(fields, '$.%[1]s.id'))", name)
			if _, err := s.db.Exec(stmt); err != nil {
				return fmt.Errorf("data: index ref %s: %w", name, err)
			}
		}
		if safeJSONField(name) {
			if _, err := s.db.Exec(refTextIndexSQL(name)); err != nil {
				return fmt.Errorf("data: index ref text %s: %w", name, err)
			}
		}
		refIndexedFields.Store(name, true)
		return nil
	})
}

// ensureTallies creates the tally metadata tables and drops any legacy SQLite
// triggers present on an existing database.
func (s *Store) ensureTallies() error {
	if _, err := s.db.Exec(tallyDDL); err != nil {
		return fmt.Errorf("data: create tally tables: %w", err)
	}
	return s.dropLegacyTriggers()
}

func (s *Store) dropLegacyTriggers() error {
	var triggerCount int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger'").Scan(&triggerCount); err != nil {
		return fmt.Errorf("data: check legacy triggers: %w", err)
	}
	if triggerCount == 0 {
		return nil
	}
	if _, err := s.db.Exec(dropLegacyTriggersSQL); err != nil {
		return fmt.Errorf("data: drop legacy triggers: %w", err)
	}
	return nil
}

func (s *Store) currentTallyRev() (tallyRev, error) {
	latestCS, err := s.LatestChangeSetNumber()
	if err != nil {
		return tallyRev{}, err
	}
	return tallyRev{
		writtenRev: s.lastWrittenRev.Load(),
		latestCS:   latestCS,
		gen:        s.tallyGen.Load(),
	}, nil
}

func (s *Store) invalidateTallyCaches() {
	s.tallyGen.Add(1)
	s.actionRunRev.Add(1)
	s.propTallies.mu.Lock()
	s.propTallies.valid = false
	s.propTallies.usage = nil
	s.propTallies.mu.Unlock()
	s.actionTallies.mu.Lock()
	s.actionTallies.valid = false
	s.actionTallies.tallies = nil
	s.actionTallies.mu.Unlock()
	s.invalidateValueTallyCache()
}

// TallyRebuild reports a rebuild: the prop and action counts observed.
type TallyRebuild struct {
	Props   int    `json:"props"`
	Actions int    `json:"actions"`
	Version string `json:"version"`
}

// RebuildTallies invalidates all in-memory tally caches and recounts prop and
// action usage on demand from the store.
func (s *Store) RebuildTallies() (TallyRebuild, error) {
	s.invalidateTallyCaches()
	usage, err := s.FieldUsage(nil)
	if err != nil {
		return TallyRebuild{}, err
	}
	actions, err := s.ActionTallies()
	if err != nil {
		return TallyRebuild{}, err
	}
	props := 0
	for _, m := range usage {
		props += len(m)
	}
	return TallyRebuild{Props: props, Actions: len(actions), Version: tallyVersion()}, nil
}

func nanoOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixNano()
}

func filterFieldUsage(src FieldUsage, kinds []string) FieldUsage {
	out := make(FieldUsage, len(src))
	if len(kinds) == 0 {
		for kind, props := range src {
			out[kind] = cloneFieldUseMap(props)
		}
		return out
	}
	for _, kind := range kinds {
		if props, ok := src[kind]; ok {
			out[kind] = cloneFieldUseMap(props)
		}
	}
	return out
}

func cloneFieldUseMap(src map[string]FieldUse) map[string]FieldUse {
	dst := make(map[string]FieldUse, len(src))
	for prop, use := range src {
		if len(use.ValueTypes) > 0 {
			use.ValueTypes = slices.Clone(use.ValueTypes)
		}
		dst[prop] = use
	}
	return dst
}

// FieldUsage reads which props the stored records of kinds hold a value in
// (every kind when kinds is empty), computed lazily on demand and cached per
// store revision. A kind with no record holding any prop is absent.
func (s *Store) FieldUsage(kinds []string) (FieldUsage, error) {
	rev, err := s.currentTallyRev()
	if err != nil {
		return nil, err
	}
	s.propTallies.mu.RLock()
	if s.propTallies.valid && s.propTallies.rev == rev {
		out := filterFieldUsage(s.propTallies.usage, kinds)
		s.propTallies.mu.RUnlock()
		return out, nil
	}
	s.propTallies.mu.RUnlock()

	usage, err := scanFieldUsage(s.db, nil)
	if err != nil {
		return nil, err
	}
	revAfter, err := s.currentTallyRev()
	if err == nil && revAfter == rev {
		s.propTallies.mu.Lock()
		s.propTallies.rev = rev
		s.propTallies.usage = usage
		s.propTallies.valid = true
		s.propTallies.mu.Unlock()
	}
	return filterFieldUsage(usage, kinds), nil
}

func fromNanoOrZero(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return fromNano(n)
}

// WorkspaceRelationUsage reads only the record columns kept as relations
// from the workspace (pinned, marked), for every kind.
func (s *Store) WorkspaceRelationUsage() (FieldUsage, error) {
	all, err := s.FieldUsage(nil)
	if err != nil {
		return nil, err
	}
	out := FieldUsage{}
	for kind, props := range all {
		for name, use := range props {
			if IsWorkspaceStatusField(name) {
				out.add(kind, name, use)
			}
		}
	}
	return out, nil
}

// ActionTally is how often one action ran (the app's dispatch, TallyActionRun)
// and how many change sets name it.
type ActionTally struct {
	Runs       int
	LastRun    time.Time
	ChangeSets int
	LastChange time.Time
}

// ActionTallies reads every action's tally, computed lazily from change_sets
// merged with explicit action_tallies run counts and cached per revision.
func (s *Store) ActionTallies() (map[string]ActionTally, error) {
	rev, err := s.currentTallyRev()
	if err != nil {
		return nil, err
	}
	runRev := s.actionRunRev.Load()

	s.actionTallies.mu.RLock()
	if s.actionTallies.valid && s.actionTallies.rev == rev && s.actionTallies.runRev == runRev {
		out := maps.Clone(s.actionTallies.tallies)
		s.actionTallies.mu.RUnlock()
		return out, nil
	}
	s.actionTallies.mu.RUnlock()

	out, err := s.computeActionTallies()
	if err != nil {
		return nil, err
	}
	revAfter, err := s.currentTallyRev()
	if err == nil && revAfter == rev && s.actionRunRev.Load() == runRev {
		s.actionTallies.mu.Lock()
		s.actionTallies.rev = rev
		s.actionTallies.runRev = runRev
		s.actionTallies.tallies = out
		s.actionTallies.valid = true
		s.actionTallies.mu.Unlock()
	}
	return maps.Clone(out), nil
}

func (s *Store) computeActionTallies() (map[string]ActionTally, error) {
	out := map[string]ActionTally{}
	rows, err := s.db.Query("SELECT action, COUNT(*), COALESCE(MAX(created_at), 0) FROM change_sets GROUP BY action")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var action string
		var n int
		var lastChange int64
		if err := rows.Scan(&action, &n, &lastChange); err != nil {
			rows.Close()
			return nil, err
		}
		out[action] = ActionTally{ChangeSets: n, LastChange: fromNanoOrZero(lastChange)}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	runRows, err := s.db.Query("SELECT action, runs, COALESCE(last_run, 0) FROM action_tallies WHERE runs > 0")
	if err != nil {
		return nil, err
	}
	defer runRows.Close()
	for runRows.Next() {
		var action string
		var runs int
		var lastRun int64
		if err := runRows.Scan(&action, &runs, &lastRun); err != nil {
			return nil, err
		}
		t := out[action]
		t.Runs = runs
		t.LastRun = fromNanoOrZero(lastRun)
		out[action] = t
	}
	return out, runRows.Err()
}

// TallyActionRun counts one run of action at at. It writes no change set.
func (s *Store) TallyActionRun(action string, at time.Time) error {
	if s == nil || s.db == nil || action == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO action_tallies (action, runs, last_run) VALUES (?, 1, ?)
		ON CONFLICT (action) DO UPDATE SET runs = runs + 1, last_run = MAX(COALESCE(last_run, 0), excluded.last_run)`, action, at.UnixNano())
	if err == nil {
		s.actionRunRev.Add(1)
	}
	return err
}

// SeedActionRuns gives the action tallies the runs of a log written before
// they were kept, once per store: it reports whether it seeded.
func (s *Store) SeedActionRuns(runs map[string]ActionTally) (bool, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck
	var have int
	if err := tx.QueryRow("SELECT COUNT(*) FROM tally_versions WHERE name = 'actionRuns'").Scan(&have); err != nil || have > 0 {
		return false, err
	}
	for action, t := range runs {
		if _, err := tx.Exec(`INSERT INTO action_tallies (action, runs, last_run) VALUES (?, ?, ?)
			ON CONFLICT (action) DO UPDATE SET runs = runs + excluded.runs, last_run = MAX(COALESCE(last_run, 0), excluded.last_run)`,
			action, t.Runs, nanoOrNil(t.LastRun)); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec("INSERT INTO tally_versions (name, version) VALUES ('actionRuns', '1')"); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	s.actionRunRev.Add(1)
	return true, nil
}
