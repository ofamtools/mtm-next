package data

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// AutoTag is one rule of a noun's autoTags: the tags a new record gets from
// what it is. A noun lists one rule per dimension (role, source, media), so a
// record is found from any of them. Tags are ordinary: they can be removed.
type AutoTag struct {
	// Tag names fixed tags (several separated by commas).
	Tag string `json:"tag,omitempty"`
	// Field tags the record with the value of this field.
	Field string `json:"field,omitempty"`
	// Part takes only part of the value: "ext" is a path's file extension.
	Part string `json:"part,omitempty"`
	// Map names the tags of a value (several separated by commas); a value it
	// does not list is its own tag.
	Map map[string]string `json:"map,omitempty"`
	// When limits the rule to records whose fields hold one of these values.
	When map[string][]string `json:"when,omitempty"`
}

// autoTagExt is the Part that reads a path's extension.
const autoTagExt = "ext"

func (r AutoTag) fits(rec Record) bool {
	for field, allowed := range r.When {
		if !slices.Contains(allowed, rec.Text(field)) {
			return false
		}
	}
	return true
}

func (r AutoTag) names(rec Record) []string {
	if !r.fits(rec) {
		return nil
	}
	names := SplitTagNames(r.Tag)
	if r.Field == "" {
		return names
	}
	value := strings.ToLower(strings.TrimSpace(rec.Text(r.Field)))
	if r.Part == autoTagExt {
		value = strings.TrimPrefix(filepath.Ext(value), ".")
	}
	if mapped, ok := r.Map[value]; ok {
		value = mapped
	}
	return append(names, SplitTagNames(value)...)
}

// autoTagsOf names the tags the rules of rec's noun give it, in rule order.
func (s Schema) autoTagsOf(rec Record) []string {
	var out []string
	for _, rule := range s.AutoTags {
		for _, name := range rule.names(rec) {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// addTag relates ref to the tag record of slug, making the record when it is
// missing, inside the open write.
func (t *txn) addTag(ref core.Ref, slug string) error {
	tag := core.Ref{Kind: KindTag, ID: slug}
	if _, err := t.s.loadRecord(t.tx, tag); errors.Is(err, ErrNotFound) {
		if err := t.createRecord(tag, CreateInput{Kind: KindTag, ID: slug, Fields: map[string]any{"name": slug}}, t.actor); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return t.apply(FieldChange{Ref: ref, Op: OpRelate, New: Relation{From: ref, Kind: RelTag, To: tag}})
}

// removeTag takes the tag off ref inside the open write.
func (t *txn) removeTag(ref core.Ref, slug string) error {
	rel, err := findRelation(t.tx, ref, RelTag, core.Ref{Kind: KindTag, ID: slug})
	if err != nil || rel == nil {
		return err
	}
	return t.apply(FieldChange{Ref: ref, Op: OpUnrelate, Old: *rel})
}

// Retag adds and removes tags on every one of refs as one undoable change. Each
// tag is written as its slug; a tag that is already so changes nothing.
func (s *Store) Retag(refs []core.Ref, add, remove []string, actor core.Actor) (*ChangeSet, error) {
	added, removed := SplitTagNames(strings.Join(add, ",")), SplitTagNames(strings.Join(remove, ","))
	if len(refs) == 0 || len(added)+len(removed) == 0 {
		return nil, errors.New("tags: name a record and a tag")
	}
	return s.write(actor, "tag", "tag "+RefText(refs[0]), 0, false, func(t *txn) error {
		for _, ref := range refs {
			for _, slug := range added {
				if err := t.addTag(ref, slug); err != nil {
					return err
				}
			}
			for _, slug := range removed {
				if err := t.removeTag(ref, slug); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
