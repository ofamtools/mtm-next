package data

import (
	"database/sql"
	"maps"
	"strings"
	"sync"
)

// Value tallies: how many active (unarchived) records hold each value of
// each finite-vocabulary property (enum or enumFrom) of each noun, computed
// lazily on demand in Go and cached in memory by store revision so record
// writes pay zero trigger overhead and repeat reads are O(1).
//
// A value is the field's value as the record's fields hold it (a local
// override is not counted).

const valueTalliesSQL = `SELECT v, COUNT(*) FROM (
	SELECT CAST(json_extract(fields, ?) AS TEXT) AS v
	FROM records
	WHERE kind = ? AND archive_status = 'active'
) WHERE v IS NOT NULL AND v <> ''
GROUP BY v`

type valueTallyKey struct {
	kind string
	prop string
}

// valueTallyState caches per-(kind, prop) value counts for the latest store
// and schema registry revision.
type valueTallyState struct {
	mu     sync.RWMutex
	valid  bool
	rev    tallyRev
	regRev int64
	byProp map[valueTallyKey]map[string]int
}

func (s *Store) isTalliedProp(kind, prop string) bool {
	if s == nil || s.reg == nil || prop == "" || IsUniversalField(prop) {
		return false
	}
	schema, ok := s.reg.Get(kind)
	if !ok {
		return false
	}
	f, ok := schema.Field(prop)
	return ok && (len(f.Enum) > 0 || f.EnumFrom != "")
}

func (s *Store) invalidateValueTallyCache() {
	s.values.mu.Lock()
	s.values.valid = false
	s.values.byProp = nil
	s.values.mu.Unlock()
}

func (s *Store) queryValueTallies(kind, prop string) (map[string]int, error) {
	jsonPath := `$."` + strings.ReplaceAll(prop, `"`, `\"`) + `"`
	var (
		rows *sql.Rows
		err  error
	)
	if st := s.stmts.prepareSlot(s.db, &s.stmts.valueTallies, valueTalliesSQL); st != nil {
		rows, err = st.Query(jsonPath, kind)
	} else {
		rows, err = s.db.Query(valueTalliesSQL, jsonPath, kind)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var v string
		var n int
		if err := rows.Scan(&v, &n); err != nil {
			return nil, err
		}
		out[v] = n
	}
	return out, rows.Err()
}

// ValueTallies reads how many active records of kind hold each value of prop,
// computed lazily on demand and cached per store revision. A value no active
// record holds is absent; a prop the schema gives no finite vocabulary has
// none.
func (s *Store) ValueTallies(kind, prop string) (map[string]int, error) {
	if !s.isTalliedProp(kind, prop) {
		return map[string]int{}, nil
	}
	rev, err := s.currentTallyRev()
	if err != nil {
		return nil, err
	}
	regRev := s.reg.Revision()
	key := valueTallyKey{kind: kind, prop: prop}

	s.values.mu.RLock()
	if s.values.valid && s.values.rev == rev && s.values.regRev == regRev {
		if cached, ok := s.values.byProp[key]; ok {
			out := maps.Clone(cached)
			s.values.mu.RUnlock()
			return out, nil
		}
	}
	s.values.mu.RUnlock()

	out, err := s.queryValueTallies(kind, prop)
	if err != nil {
		return nil, err
	}
	revAfter, err := s.currentTallyRev()
	if err == nil && revAfter == rev && s.reg.Revision() == regRev {
		s.values.mu.Lock()
		if !s.values.valid || s.values.rev != rev || s.values.regRev != regRev {
			s.values.byProp = map[valueTallyKey]map[string]int{}
			s.values.rev = rev
			s.values.regRev = regRev
			s.values.valid = true
		}
		s.values.byProp[key] = out
		s.values.mu.Unlock()
	}
	return maps.Clone(out), nil
}

// RebuildValueTallies invalidates the in-memory value tally cache so the next
// read recounts from the records.
func (s *Store) RebuildValueTallies() error {
	s.tallyGen.Add(1)
	s.invalidateValueTallyCache()
	return nil
}
