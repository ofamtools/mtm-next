package values

import "slices"

// RefListRing is one register's ordered refs and current position.
type RefListRing struct {
	Refs    []Ref
	Current Ref
}

// NewRefListRing reads the editable ref-list properties from a register.
func NewRefListRing(register Record) RefListRing {
	var ring RefListRing
	fields := Args(register.Raw())
	for _, value := range fields.Strings("cycleRefs") {
		if ref, ok := ParseRef(value); ok {
			ring = ring.Add(ref)
		}
	}
	ring.Current, _ = fields.Ref("cycleCurrent")
	return ring
}

// Properties returns the register's ref-list slot, independent of its yank.
func (r RefListRing) Properties() Map {
	items := make([]string, len(r.Refs))
	for i, ref := range r.Refs {
		items[i] = ref.String()
	}
	return Map{"cycleRefs": items, "cycleCurrent": r.Current.String()}
}

// Add appends a ref once without moving the current position.
func (r RefListRing) Add(ref Ref) RefListRing {
	if !ref.IsZero() && !slices.Contains(r.Refs, ref) {
		r.Refs = append(slices.Clone(r.Refs), ref)
	}
	return r
}

// Remove drops a ref and clears the cursor if it pointed to that ref.
func (r RefListRing) Remove(ref Ref) RefListRing {
	if i := slices.Index(r.Refs, ref); i >= 0 {
		r.Refs = slices.Delete(slices.Clone(r.Refs), i, i+1)
	}
	if r.Current == ref {
		r.Current = Ref{}
	}
	return r
}

// Step wraps in either direction. An unset cursor starts at the first or last ref.
func (r RefListRing) Step(direction int) (RefListRing, bool) {
	n := len(r.Refs)
	if n == 0 {
		return r, false
	}
	i := slices.Index(r.Refs, r.Current)
	if i < 0 && direction < 0 {
		i = 0
	}
	r.Current = r.Refs[(i+direction+n)%n]
	return r, true
}
