package data

import (
	"encoding/json"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// ChangeMatch picks change sets by what they did: those with one of Actions,
// and those that set a status column to one of Statuses.
type ChangeMatch struct {
	Actions  []string
	Statuses []string
}

// Matched returns the changes of cs that match, and the action or status that
// matched. A change set whose action matches matches with every change.
func (m ChangeMatch) Matched(registry *Registry, cs ChangeSet) ([]FieldChange, string) {
	if slices.Contains(m.Actions, cs.Action) {
		return cs.Changes, cs.Action
	}
	var out []FieldChange
	var status string
	for _, change := range cs.Changes {
		value, _ := change.New.(string)
		if change.Op != OpField || !slices.Contains(m.Statuses, value) || value == change.Old {
			continue
		}
		schema, _ := registry.Get(change.Ref.Kind)
		if slices.ContainsFunc(schema.StatusColumns, func(column StatusColumn) bool { return column.Name == change.Field }) {
			out, status = append(out, change), value
		}
	}
	return out, status
}

// HistoryMatching returns up to limit change sets that match, newest first:
// all of them, or the ones that touched ref.
func (s *Store) HistoryMatching(ref *core.Ref, match ChangeMatch, limit int) ([]ChangeSet, error) {
	if limit <= 0 || len(match.Actions)+len(match.Statuses) == 0 {
		return nil, nil
	}
	query, args := "SELECT "+changeSetCols+" FROM change_sets c", []any{}
	var where []string
	if ref != nil {
		query += " JOIN change_targets t ON t.change_set = c.number"
		where, args = append(where, "t.kind = ? AND t.id = ?"), append(args, ref.Kind, ref.ID)
	}
	var any []string
	for _, action := range match.Actions {
		any, args = append(any, "c.action = ?"), append(args, action)
	}
	for _, status := range match.Statuses {
		// The text of the change narrows the rows; Matched decides.
		value, err := json.Marshal(status)
		if err != nil {
			return nil, err
		}
		any, args = append(any, "instr(c.changes, ?) > 0"), append(args, `"new":`+string(value))
	}
	where = append(where, "("+strings.Join(any, " OR ")+")")
	rows, err := s.db.Query(query+" WHERE "+strings.Join(where, " AND ")+" ORDER BY c.number DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChangeSet
	for len(out) < limit && rows.Next() {
		cs, err := scanChangeSet(rows)
		if err != nil {
			return nil, err
		}
		if changes, _ := match.Matched(s.Registry(), cs); len(changes) > 0 {
			out = append(out, cs)
		}
	}
	return out, rows.Err()
}
