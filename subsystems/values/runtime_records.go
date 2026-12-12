package values

// runtimeSubject exposes transient collection values through their owning region.
// Persisted records retain their owning peer and writer.
func (r Record) runtimeSubject() (RuntimeSubject, bool) {
	if !r.transient {
		return RuntimeSubject{}, false
	}
	ref := r.Ref()
	props := func() Map { return runtimeProperties(r.Raw(), Map{"title": r.HumanTitle()}, ref) }
	return RuntimeSubject{ref, props, true, &r, func(screen Screen, patch Map) Screen {
		return screen.mapRuntimeRegions(func(region Region) Region { return region.patchRuntimeRecord(ref, patch) })
	}}, true
}
func (r Region) patchRuntimeRecord(ref Ref, patch Map) Region {
	for _, rec := range r.nav.Items().Items() {
		if rec.Ref() != ref {
			continue
		}
		fresh := rec.patchRuntime(patch)
		r = r.refreshRecord(ref, fresh)
	}
	return r
}

func (r Record) patchRuntime(patch Map) Record {
	raw := patchProperties(r.Raw(), patch)
	ref := r.Ref()
	return NewRecord(runtimeRef(raw, ref.Kind, ref.ID), r.Schema(), raw, r.reader, r.writer).withTransient(r.transient)
}

func (r Record) withTransient(transient bool) Record { r.transient = transient; return r }
