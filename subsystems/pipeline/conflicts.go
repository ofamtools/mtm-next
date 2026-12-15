package pipeline

import (
	"path"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// RunConflict describes a file-touch or owned-glob overlap between two active runs.
type RunConflict struct {
	RunA  values.Ref `json:"runA"`
	RunB  values.Ref `json:"runB"`
	Files []string   `json:"files,omitempty"`
	Globs []string   `json:"globs,omitempty"`
	Kind  string     `json:"kind"`
}

// Involves reports whether ref is either side of this pairwise conflict.
func (c RunConflict) Involves(ref values.Ref) bool { return c.RunA == ref || c.RunB == ref }

// MatchesPair reports whether this conflict connects a and b in either order.
func (c RunConflict) MatchesPair(a, b values.Ref) bool {
	return (c.RunA == a && c.RunB == b) || (c.RunA == b && c.RunB == a)
}

// IsExactFileConflict reports whether both runs directly touched at least one identical file.
func (c RunConflict) IsExactFileConflict() bool { return len(c.Files) > 0 }

// Other returns the peer run ref opposite ref.
func (c RunConflict) Other(ref values.Ref) values.Ref {
	if c.RunA == ref {
		return c.RunB
	}
	if c.RunB == ref {
		return c.RunA
	}
	return values.Ref{}
}

// CloneFiles returns a sorted defensive copy of the colliding file paths.
func (c RunConflict) CloneFiles() []string { return slices.Clone(c.Files) }

// Clone returns a defensive copy of the RunConflict value.
func (c RunConflict) Clone() RunConflict {
	return RunConflict{
		RunA:  c.RunA,
		RunB:  c.RunB,
		Files: slices.Clone(c.Files),
		Globs: slices.Clone(c.Globs),
		Kind:  c.Kind,
	}
}

// ConflictReport is a sealed matrix of exact file collisions and glob scope overlaps
// computed across active pipeline runs.
type ConflictReport struct {
	runs      []values.Ref
	conflicts []RunConflict
}

// CheckConflicts compares TouchedFiles (exact collision) and OwnedGlobs (scope overlap)
// across every pair of runs.
func CheckConflicts(runs []Run) ConflictReport {
	refs := make([]values.Ref, 0, len(runs))
	touched := make([][]string, len(runs))
	globs := make([][]string, len(runs))
	for i, run := range runs {
		refs = append(refs, run.Ref())
		touched[i] = normalizePathList(run.TouchedFiles())
		globs[i] = normalizePathList(run.OwnedGlobs())
	}

	var conflicts []RunConflict
	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			files := intersectSorted(touched[i], touched[j])
			globOverlaps := detectGlobOverlaps(globs[i], touched[i], globs[j], touched[j])
			if len(files) == 0 && len(globOverlaps) == 0 {
				continue
			}
			kind := "glob"
			switch {
			case len(files) > 0 && len(globOverlaps) > 0:
				kind = "both"
			case len(files) > 0:
				kind = "file"
			}
			conflicts = append(conflicts, RunConflict{
				RunA:  refs[i],
				RunB:  refs[j],
				Files: files,
				Globs: globOverlaps,
				Kind:  kind,
			})
		}
	}
	return ConflictReport{runs: refs, conflicts: conflicts}
}

// SafeToMerge returns every run ref in input order that has zero exact file collisions.
func (r ConflictReport) SafeToMerge() []values.Ref {
	blocked := map[values.Ref]bool{}
	for _, c := range r.conflicts {
		if !c.IsExactFileConflict() {
			continue
		}
		for _, ref := range r.runs {
			if c.Involves(ref) {
				blocked[ref] = true
			}
		}
	}
	out := make([]values.Ref, 0, len(r.runs))
	for _, ref := range r.runs {
		if !blocked[ref] {
			out = append(out, ref)
		}
	}
	return out
}

// ConflictsFor returns defensive copies of all conflicts involving ref.
func (r ConflictReport) ConflictsFor(ref values.Ref) []RunConflict {
	var out []RunConflict
	for _, c := range r.conflicts {
		if c.Involves(ref) {
			out = append(out, c.Clone())
		}
	}
	return out
}

// FileConflictPeers returns sorted peer run refs that share at least one exact touched file with ref.
func (r ConflictReport) FileConflictPeers(ref values.Ref) []values.Ref {
	seen := map[values.Ref]bool{}
	var out []values.Ref
	for _, c := range r.conflicts {
		if !c.IsExactFileConflict() || !c.Involves(ref) {
			continue
		}
		peer := c.Other(ref)
		if !peer.IsZero() && !seen[peer] {
			seen[peer] = true
			out = append(out, peer)
		}
	}
	slices.SortFunc(out, func(a, b values.Ref) int { return strings.Compare(a.String(), b.String()) })
	return out
}

// AllConflicts returns defensive copies of all detected pairwise conflicts.
func (r ConflictReport) AllConflicts() []RunConflict {
	out := make([]RunConflict, len(r.conflicts))
	for i, c := range r.conflicts {
		out[i] = c.Clone()
	}
	return out
}

// HasConflicts reports whether any exact file collision or glob scope overlap was detected.
func (r ConflictReport) HasConflicts() bool { return len(r.conflicts) > 0 }

// HasFileConflicts reports whether any pair of runs has an exact touched-file collision.
func (r ConflictReport) HasFileConflicts() bool {
	for _, c := range r.conflicts {
		if c.IsExactFileConflict() {
			return true
		}
	}
	return false
}

// OverlappingFiles returns the exact sorted file paths touched by both a and b.
func (r ConflictReport) OverlappingFiles(a, b values.Ref) []string {
	for _, c := range r.conflicts {
		if c.MatchesPair(a, b) {
			return c.CloneFiles()
		}
	}
	return nil
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = path.Clean(p)
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "." {
		return ""
	}
	return p
}

func normalizePathList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		clean := normalizePath(raw)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	slices.Sort(out)
	return out
}

func intersectSorted(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out []string
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, a[i])
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return out
}

func detectGlobOverlaps(globsA, touchedA, globsB, touchedB []string) []string {
	seen := map[string]bool{}
	add := func(label string) {
		if label != "" && !seen[label] {
			seen[label] = true
		}
	}
	for _, ga := range globsA {
		for _, gb := range globsB {
			if globsOverlap(ga, gb) {
				if ga == gb {
					add(ga)
				} else {
					pair := []string{ga, gb}
					slices.Sort(pair)
					add(pair[0] + " <-> " + pair[1])
				}
			}
		}
		for _, fb := range touchedB {
			if matchGlob(ga, fb) {
				add(ga + " ~ " + fb)
			}
		}
	}
	for _, gb := range globsB {
		for _, fa := range touchedA {
			if matchGlob(gb, fa) {
				add(gb + " ~ " + fa)
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for item := range seen {
		out = append(out, item)
	}
	slices.Sort(out)
	return out
}

func globsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b || matchGlob(a, b) || matchGlob(b, a) {
		return true
	}
	pa, pb := globStaticPrefix(a), globStaticPrefix(b)
	if pa != "" && pb != "" {
		if pa == pb || strings.HasPrefix(pa, pb+"/") || strings.HasPrefix(pb, pa+"/") {
			return true
		}
	}
	if pa == "" && (strings.HasPrefix(a, "**") || strings.HasPrefix(a, "*")) {
		return true
	}
	if pb == "" && (strings.HasPrefix(b, "**") || strings.HasPrefix(b, "*")) {
		return true
	}
	return false
}

func globStaticPrefix(pattern string) string {
	segs := strings.Split(pattern, "/")
	var prefix []string
	for _, seg := range segs {
		if strings.ContainsAny(seg, "*?[") {
			break
		}
		prefix = append(prefix, seg)
	}
	return strings.Join(prefix, "/")
}

func matchGlob(pattern, target string) bool {
	if pattern == "" || target == "" {
		return false
	}
	if pattern == target {
		return true
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(target, "/"))
}

func matchSegments(pat, tgt []string) bool {
	if len(pat) == 0 {
		return len(tgt) == 0
	}
	if pat[0] == "**" {
		if matchSegments(pat[1:], tgt) {
			return true
		}
		return len(tgt) > 0 && matchSegments(pat, tgt[1:])
	}
	if len(tgt) == 0 {
		return false
	}
	ok, err := path.Match(pat[0], tgt[0])
	if err != nil || !ok {
		return false
	}
	return matchSegments(pat[1:], tgt[1:])
}
