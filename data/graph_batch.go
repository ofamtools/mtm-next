package data

import (
	"ofam.dev/ochazuke/core"
)

// RelationsBatch reads incident edges through the endpoint indexes, preserving
// the same stored-then-served ordering as Related(ref, "", Both).
func (s *Store) RelationsBatch(refs []core.Ref) (map[core.Ref][]Relation, error) {
	byKind := groupGraphRefs(refs)
	out := make(map[core.Ref][]Relation, len(refs))
	for kind, ids := range byKind {
		rels, err := s.projectRelations(kind, ids)
		if err != nil {
			return nil, err
		}
		for _, rel := range rels {
			if rel.From.Kind == kind && ids[rel.From.ID] {
				out[rel.From] = append(out[rel.From], rel)
			}
			if rel.To != rel.From && rel.To.Kind == kind && ids[rel.To.ID] {
				out[rel.To] = append(out[rel.To], rel)
			}
		}
		for id := range ids {
			ref := core.Ref{Kind: kind, ID: id}
			out[ref] = append(out[ref], s.servedRelations(ref, "", Both)...)
		}
	}
	return out, nil
}

// GetCurrentBatch is GetCurrent for a set of addresses. Missing records are
// absent from the result; stored shadows and served records use the same merge.
func (s *Store) GetCurrentBatch(refs []core.Ref) (map[core.Ref]Record, error) {
	out := make(map[core.Ref]Record, len(refs))
	for kind, ids := range groupGraphRefs(refs) {
		local, err := loadLocal(s.db, kind, "")
		if err != nil {
			return nil, err
		}
		ordered := sortedProjectIDs(ids)
		for start := 0; start < len(ordered); start += sqlInBatchSize {
			batch := ordered[start:min(start+sqlInBatchSize, len(ordered))]
			args := []any{kind}
			for _, id := range batch {
				args = append(args, id)
			}
			rows, err := s.db.Query("SELECT "+recordCols+" FROM records WHERE kind = ? AND id IN ("+placeholders(len(batch))+")", args...)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				rec, err := scanRecord(rows)
				if err != nil {
					rows.Close()
					return nil, err
				}
				rec.Local = local[rec.Ref()]
				s.coerce(&rec)
				out[rec.Ref()] = rec
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, err
			}
		}
		for ref, served := range s.servedRecords(kind, ordered) {
			if shadow, ok := out[ref]; ok {
				out[ref] = withSourceFields(served, &shadow)
			} else {
				out[ref] = served
			}
		}
	}
	return out, nil
}

func groupGraphRefs(refs []core.Ref) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, ref := range refs {
		if out[ref.Kind] == nil {
			out[ref.Kind] = map[string]bool{}
		}
		out[ref.Kind][ref.ID] = true
	}
	return out
}

// GraphRelations reads every stored relation in one scan, then includes the
// edges contributed by served sources for the supplied live addresses.
func (s *Store) GraphRelations(refs []core.Ref) ([]Relation, error) {
	relations, err := queryRelations(s.db, "1")
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		relations = append(relations, s.servedRelations(ref, "", Both)...)
	}
	return relations, nil
}
