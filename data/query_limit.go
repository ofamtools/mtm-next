package data

import (
	"strings"

	"ofam.dev/ochazuke/core"
)

const queryOrderAsc = " ORDER BY created_at, seq"

// canPushLimit reports whether q's Limit and Offset can run in SQL: nothing
// that filters or sorts in Go (roots, pins, marks, tags, search,
// arbitrary field sort) is set, so the SQL row order and count are the final ones.
func canPushLimit(q Query) bool {
	return q.Limit > 0 && (q.Parent == nil || q.MatchRefText) && !q.Roots && !q.PinnedOnly && !q.MarkedOnly &&
		q.Tag == "" && q.Query == "" &&
		(q.SortField == "" || q.SortField == "createdAt" || q.SortField == "updatedAt")
}

func pushedLimitOrder(q Query) string {
	switch q.SortField {
	case "updatedAt":
		if q.SortDesc {
			// Matches records_kind_archive_updated (updated_at DESC, seq ASC) with no temp B-tree
			// and preserves Go's SortStableFunc tie order.
			return " ORDER BY updated_at DESC, seq ASC"
		}
		return " ORDER BY updated_at, seq"
	default:
		if q.SortDesc {
			return " ORDER BY created_at DESC, seq DESC"
		}
		return queryOrderAsc
	}
}

// queryPushedLimit runs a canPushLimit query with LIMIT/OFFSET in SQL and a
// COUNT(*) for Total, decoding only the rows it returns.
func (s *Store) queryPushedLimit(q Query, sqlText string, args []any, local map[core.Ref]map[string]any) (QueryResult, error) {
	var res QueryResult
	where := strings.TrimSuffix(strings.TrimPrefix(sqlText, "SELECT "+recordCols+" FROM records"), queryOrderAsc)
	if err := s.db.QueryRow("SELECT COUNT(*) FROM records"+where, args...).Scan(&res.Total); err != nil {
		return res, err
	}
	order := pushedLimitOrder(q)
	rows, err := s.db.Query("SELECT "+recordCols+" FROM records"+where+order+" LIMIT ? OFFSET ?", append(args, q.Limit, max(q.Offset, 0))...)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		rec, err := scanRecord(rows)
		if err != nil {
			return res, err
		}
		rec.Local = local[rec.Ref()]
		s.coerce(&rec)
		res.Items = append(res.Items, rec)
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	return res, s.projectProgress(q.Kind, res.Items)
}
