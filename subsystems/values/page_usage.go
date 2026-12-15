package values

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"
)

// PageUsageKind is the stored record kind for the usage of a route.
const PageUsageKind = "page.usage"

// PageUsage records the times a route was entered and left.
type PageUsage struct {
	LastAccessed time.Time
	LastExited   time.Time
	Visits       int
}

// ReadPageUsage decodes the editable usage properties from a record.
func ReadPageUsage(record Record) PageUsage {
	return PageUsageFromProperties(record.Raw())
}

// PageUsageFromProperties reads usage inside an observation transaction.
func PageUsageFromProperties(props Map) PageUsage {
	fields := Args(props)
	access, _ := time.Parse(time.RFC3339Nano, fields.String("lastAccessed", ""))
	exit, _ := time.Parse(time.RFC3339Nano, fields.String("lastExited", ""))
	visits, _ := strconv.Atoi(fmt.Sprint(props["visitCount"]))
	return PageUsage{LastAccessed: access, LastExited: exit, Visits: visits}
}

// Access counts a visit and keeps the latest observation.
func (u PageUsage) Access(at time.Time) PageUsage {
	u.Visits++
	u.LastAccessed = latestUsageTime(u.LastAccessed, at)
	return u
}

// Exit records the most recent departure without changing the visit count.
func (u PageUsage) Exit(at time.Time) PageUsage {
	u.LastExited = latestUsageTime(u.LastExited, at)
	return u
}

// Merge combines usage across the variants of a page.
func (u PageUsage) Merge(other PageUsage) PageUsage {
	return PageUsage{
		LastAccessed: latestUsageTime(u.LastAccessed, other.LastAccessed),
		LastExited:   latestUsageTime(u.LastExited, other.LastExited),
		Visits:       u.Visits + other.Visits,
	}
}

// Frecency weights visits by the age of the last access with a 72-hour half-life.
func (u PageUsage) Frecency(at time.Time) float64 {
	if u.LastAccessed.IsZero() || u.Visits <= 0 {
		return 0
	}
	age := max(0, at.Sub(u.LastAccessed).Hours())
	return float64(u.Visits) * math.Exp2(-age/72)
}

func latestUsageTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b.UTC()
	}
	return a
}

// PageVisit names a route and the page definition behind it.
type PageVisit struct {
	Key  string
	View string
}

// Ref identifies the usage record independently of the route's punctuation.
func (v PageVisit) Ref() Ref {
	return Ref{Kind: PageUsageKind, ID: fmt.Sprintf("%x", sha256.Sum256([]byte(v.Key)))}
}

// Properties maps the observation to the user-editable usage record.
func (u PageUsage) Properties() Map {
	fields := Map{"visitCount": u.Visits}
	if !u.LastAccessed.IsZero() {
		fields["lastAccessed"] = u.LastAccessed.Format(time.RFC3339Nano)
	}
	if !u.LastExited.IsZero() {
		fields["lastExited"] = u.LastExited.Format(time.RFC3339Nano)
	}
	return fields
}

// visit identifies the page without the parameters it edits in place, so
// refining a search is one visit to one page.
func (p Page) visit() PageVisit {
	route := p.route
	if len(p.inPlaceParams) > 0 {
		route.Params = maps.Clone(route.Params)
		for _, name := range p.inPlaceParams {
			delete(route.Params, name)
		}
	}
	return PageVisit{Key: route.Key(), View: route.View}
}

// visitChain is the mounted base page and its active inner pages, each once.
func (s Screen) visitChain() []PageVisit {
	var chain []PageVisit
	for page, ok := s.layers.Base().Page(), true; ok; _, page, ok = page.jumpChild() {
		if visit := page.visit(); visit.View != "" && !slices.Contains(chain, visit) {
			chain = append(chain, visit)
		}
	}
	return chain
}

// PageUsageTransition reports the changed routes, then remembers the current
// chain so repaints, overlays and input on the same pages add no visits.
func (s Screen) PageUsageTransition(exiting bool) (Screen, []PageVisit, []PageVisit) {
	var current []PageVisit
	if !exiting {
		current = s.visitChain()
	}
	if slices.Equal(s.pageVisits, current) {
		return s, nil, nil
	}
	accessed := slices.DeleteFunc(slices.Clone(current), func(visit PageVisit) bool {
		return slices.Contains(s.pageVisits, visit)
	})
	exited := slices.DeleteFunc(slices.Clone(s.pageVisits), func(visit PageVisit) bool {
		return slices.Contains(current, visit)
	})
	s.pageVisits = current
	return s, accessed, exited
}
