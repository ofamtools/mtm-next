package data

import (
	"fmt"
	"maps"
)

// ProgressSpec counts active children that point at a record and those checked.
// Its outputs are projected on read, so item edits need no parent writes.
type ProgressSpec struct {
	Kind       string `json:"kind"`
	Parent     string `json:"parent"`
	Checked    string `json:"checked"`
	DoneCount  string `json:"doneCount"`
	TotalCount string `json:"totalCount"`
	Status     string `json:"status"`
	Active     string `json:"active"`
	Done       string `json:"done"`
	Archived   string `json:"archived"`
}

type progressCounts struct{ done, total int }

// projectProgress batches the requested roots by kind, including mixed searches.
func (s *Store) projectProgress(kind string, records []Record) error {
	if len(records) == 0 {
		return nil
	}
	groups := map[string][]*Record{}
	if kind != "" {
		if schema, _ := s.reg.Get(kind); schema.Progress == nil {
			return nil
		}
		groups[kind] = make([]*Record, 0, len(records))
	}
	for i := range records {
		r := &records[i]
		if kind == "" {
			if schema, _ := s.reg.Get(r.Kind); schema.Progress == nil {
				continue
			}
		}
		groups[r.Kind] = append(groups[r.Kind], r)
	}
	for kind, roots := range groups {
		if err := s.projectRoots(kind, roots); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) projectRoots(kind string, roots []*Record) error {
	schema, _ := s.reg.Get(kind)
	p := schema.Progress
	if p == nil {
		return nil
	}
	ids := make([]string, len(roots))
	for i, r := range roots {
		ids[i] = r.ID
	}
	counts, err := s.progressByParent(kind, p, ids)
	if err != nil {
		return err
	}
	for _, r := range roots {
		n := counts[r.ID]
		status := p.Active
		if r.IsArchived() {
			status = p.Archived
		} else if n.total > 0 && n.done == n.total {
			status = p.Done
		}
		r.Fields = maps.Clone(r.Fields)
		if r.Fields == nil {
			r.Fields = map[string]any{}
		}
		r.Fields[p.DoneCount], r.Fields[p.TotalCount], r.Fields[p.Status] = n.done, n.total, status
		if len(r.Local) > 0 {
			r.Local = maps.Clone(r.Local)
			delete(r.Local, p.DoneCount)
			delete(r.Local, p.TotalCount)
			delete(r.Local, p.Status)
		}
	}
	return nil
}

// Keep the indexed parent path in the first branch. A local parent replaces
// the stored one, including when it moves a child into or out of this batch.
func (s *Store) progressByParent(kind string, p *ProgressSpec, ids []string) (map[string]progressCounts, error) {
	if !safeJSONField(p.Parent) {
		return nil, fmt.Errorf("invalid parent field %q", p.Parent)
	}
	rows, err := s.db.Query(`WITH roots AS (SELECT value FROM json_each(?1)), children AS (
  SELECT r.id, r.fields, json_extract(r.fields, '$.`+p.Parent+`.id') AS parent
  FROM records r WHERE r.kind=?2 AND +r.archive_status=?3
  AND json_extract(r.fields, '$.`+p.Parent+`.id') IN roots
  AND json_extract(r.fields, '$.`+p.Parent+`.kind')=?4
  AND NOT EXISTS (SELECT 1 FROM local_overrides WHERE kind=r.kind AND id=r.id AND field=?5)
  UNION ALL
  SELECT r.id, r.fields, json_extract(o.value,'$.id')
  FROM local_overrides o JOIN records r ON r.kind=o.kind AND r.id=o.id
  WHERE o.kind=?2 AND o.field=?5 AND r.archive_status=?3
  AND json_extract(o.value,'$.id') IN roots AND json_extract(o.value,'$.kind')=?4
 )
 SELECT parent, count(*), count(*) FILTER (WHERE
  CASE WHEN c.id IS NULL THEN json_extract(i.fields,?6) ELSE json_extract(c.value,'$') END IN (1,'true'))
 FROM children i LEFT JOIN local_overrides c ON c.kind=?2 AND c.id=i.id AND c.field=?7
 GROUP BY parent`, toJSON(ids), p.Kind, ArchiveActive, kind, p.Parent, "$."+p.Checked, p.Checked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]progressCounts)
	for rows.Next() {
		var id string
		var n progressCounts
		if err := rows.Scan(&id, &n.total, &n.done); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
