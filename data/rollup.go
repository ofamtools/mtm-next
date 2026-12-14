package data

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"ofam.dev/ochazuke/core"
)

type rollupRelation struct {
	OwnerKind   string
	Kind        string
	Direction   string
	TargetKinds []string
	Rollup      RollupSpec
}

type relationRollupCatalog struct {
	mu       sync.Mutex
	revision int64
	specs    []rollupRelation
}

type rollupCatalogKey struct{}

// rollupCatalog shares immutable declarations with stores using the same
// registry. A registry edit invalidates the cached declarations.
func (r *Registry) rollupCatalog() []rollupRelation {
	catalog := r.Attached(rollupCatalogKey{}, func() any {
		return &relationRollupCatalog{revision: -1}
	}).(*relationRollupCatalog)
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	r.mu.RLock()
	defer r.mu.RUnlock()
	if catalog.revision == r.rev {
		return catalog.specs
	}
	var specs []rollupRelation
	for _, kind := range r.order {
		for _, rel := range r.byKey[kind].Relations {
			if rel.Rollup == nil || (rel.Rollup.CountField == "" && rel.Rollup.AnyField == "") {
				continue
			}
			specs = append(specs, rollupRelation{
				OwnerKind: kind, Kind: rel.Kind, Direction: rel.Direction,
				TargetKinds: rel.TargetKinds, Rollup: *rel.Rollup,
			})
		}
	}
	catalog.revision, catalog.specs = r.rev, specs
	return specs
}

type rollupTarget struct {
	owner core.Ref
	spec  int
}

func (t *txn) refreshRelationRollups() error {
	decls := t.s.Registry().rollupCatalog()
	if len(decls) == 0 {
		return nil
	}
	seen := map[rollupTarget]bool{}
	for i, spec := range decls {
		owners, err := t.changedRollupOwners(spec)
		if err != nil {
			return err
		}
		for owner := range owners {
			seen[rollupTarget{owner: owner, spec: i}] = true
		}
	}
	// Stable ordering keeps history consistent even for multi-owner writes.
	targets := make([]rollupTarget, 0, len(seen))
	for target := range seen {
		targets = append(targets, target)
	}
	slices.SortFunc(targets, func(a, b rollupTarget) int {
		if a.spec != b.spec {
			return a.spec - b.spec
		}
		return strings.Compare(a.owner.ID, b.owner.ID)
	})
	for _, target := range targets {
		before := len(t.changes)
		if err := t.updateRelationRollup(target.owner, decls[target.spec]); err != nil {
			return err
		}
		if len(t.changes) != before {
			if err := t.stamp(target.owner, t.touched[target.owner]); err != nil {
				return err
			}
		}
	}
	return nil
}

type rollupEnds struct {
	owner, member core.Ref
}

func (spec rollupRelation) pairs(edge relationFootprint) []rollupEnds {
	if spec.Kind != edge.kind {
		return nil
	}
	var ends []rollupEnds
	if spec.Direction != DirectionIncoming && edge.from.Kind == spec.OwnerKind && spec.memberKind(edge.to.Kind) {
		ends = append(ends, rollupEnds{owner: edge.from, member: edge.to})
	}
	if (spec.Direction == DirectionIncoming || spec.Direction == DirectionBoth) &&
		edge.to.Kind == spec.OwnerKind && spec.memberKind(edge.from.Kind) {
		ends = append(ends, rollupEnds{owner: edge.to, member: edge.from})
	}
	return ends
}

func (spec rollupRelation) memberKind(kind string) bool {
	return len(spec.TargetKinds) == 0 || slices.Contains(spec.TargetKinds, kind)
}

func (t *txn) changedRollupOwners(spec rollupRelation) (map[core.Ref]bool, error) {
	owners := map[core.Ref]bool{}
	members := map[core.Ref]bool{}
	created := map[core.Ref]bool{}
	for _, change := range t.changes {
		switch change.Op {
		case OpRelate, OpUnrelate:
			if edge, ok := changeRelationFootprint(change); ok {
				for _, ends := range spec.pairs(edge) {
					owners[ends.owner] = true
				}
			}
		case OpCreate, OpDelete:
			if change.Op == OpCreate && change.Ref.Kind == spec.OwnerKind {
				created[change.Ref] = true
			}
			if spec.memberKind(change.Ref.Kind) {
				members[change.Ref] = true
			}
		case OpField, OpLocal, OpSource, OpStatus:
			if spec.memberKind(change.Ref.Kind) && t.changesRollupMember(spec.Rollup, change) {
				members[change.Ref] = true
			}
		}
	}
	refs := make(map[core.Ref]bool, len(created)+len(members))
	for ref := range members {
		refs[ref] = true
	}
	for ref := range created {
		refs[ref] = true
	}
	for ref := range refs {
		rels, err := relationsOf(t.tx, ref, spec.Kind, Both)
		if err != nil {
			return nil, err
		}
		for _, linked := range rels {
			edge := relationFootprint{from: linked.From, kind: linked.Kind, to: linked.To}
			for _, ends := range spec.pairs(edge) {
				if (ends.member == ref && members[ref]) || (ends.owner == ref && created[ref]) {
					owners[ends.owner] = true
				}
			}
		}
	}
	return owners, nil
}

func (t *txn) changesRollupMember(spec RollupSpec, change FieldChange) bool {
	// flushTouched can stamp readAt for a content edit. Include that
	// dependency even though the stamp itself has no FieldChange.
	return slices.Contains(spec.EmptyFields, change.Field) ||
		(spec.ActiveOnly && change.Field == ColArchiveStatus) ||
		(t.touched[change.Ref] && slices.Contains(spec.EmptyFields, fieldReadAt))
}

func relationRollupDirection(direction string) RelationDir {
	switch direction {
	case DirectionIncoming:
		return Incoming
	case DirectionBoth:
		return Both
	default:
		return Outgoing
	}
}

func (t *txn) updateRelationRollup(ref core.Ref, rel rollupRelation) error {
	owner, err := t.s.loadRecord(t.tx, ref)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	count, err := t.countRelationRollup(ref, rel)
	if err != nil {
		return err
	}
	if err := t.setRollupValue(*owner, rel.Rollup.CountField, count); err != nil {
		return err
	}
	return t.setRollupValue(*owner, rel.Rollup.AnyField, count > 0)
}

func (t *txn) countRelationRollup(owner core.Ref, rel rollupRelation) (int, error) {
	edges, err := relationsOf(t.tx, owner, rel.Kind, relationRollupDirection(rel.Direction))
	if err != nil {
		return 0, err
	}
	count := 0
	seen := map[core.Ref]bool{}
	for _, edge := range edges {
		ref := edge.Other(owner)
		if seen[ref] || !rel.memberKind(ref.Kind) {
			continue
		}
		seen[ref] = true
		member, err := t.s.loadRecord(t.tx, ref)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if rel.Rollup.matches(*member) {
			count++
		}
	}
	return count, nil
}

func (spec RollupSpec) matches(member Record) bool {
	if spec.ActiveOnly && member.ArchiveStatus != ArchiveActive {
		return false
	}
	for _, field := range spec.EmptyFields {
		if member.Text(field) != "" {
			return false
		}
	}
	return true
}

func (t *txn) setRollupValue(owner Record, field string, value any) error {
	if field == "" {
		return nil
	}
	op, fields := OpField, owner.Fields
	if _, local := owner.Local[field]; local || owner.SourceOwned[field] {
		op, fields = OpLocal, owner.Local
	}
	old, have := fields[field]
	if have && equalJSON(old, value) {
		return nil
	}
	return t.apply(FieldChange{
		Ref: owner.Ref(), Op: op, Field: field,
		Old: old, HadOld: have, New: value, HasNew: true,
	})
}

// backfillRelationRollups initializes existing records when their configured
// rollups change. The version update and property writes are atomic. This is
// store bookkeeping, so opening a database cannot add an undo entry.
func (s *Store) backfillRelationRollups() error {
	if s.memory {
		return nil
	}
	decls := s.Registry().rollupCatalog()
	if len(decls) == 0 {
		return nil
	}
	version := toJSON(decls)
	if current, err := rollupVersion(s.db); err != nil || current == version {
		return err
	}
	return s.writeBookkeeping(func(tx *sql.Tx) error {
		if current, err := rollupVersion(tx); err != nil || current == version {
			return err
		}
		t := &txn{s: s, tx: tx, touched: map[core.Ref]bool{}}
		for _, spec := range decls {
			owners, err := recordsOfKind(tx, spec.OwnerKind)
			if err != nil {
				return err
			}
			for _, owner := range owners {
				if err := t.updateRelationRollup(owner.Ref(), spec); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec(`INSERT INTO tally_versions (name, version) VALUES ('relationRollups', ?)
			ON CONFLICT (name) DO UPDATE SET version = excluded.version`, version)
		return err
	})
}

func rollupVersion(q querier) (string, error) {
	var version string
	err := q.QueryRow("SELECT version FROM tally_versions WHERE name = 'relationRollups'").Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("data: read relation rollup version: %w", err)
	}
	return version, nil
}
