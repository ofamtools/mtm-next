package mtmnext_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

// TestReservedBindingHygiene enforces the owner's reserved-key invariants across
// every default binding:
//   - "[" and "]" (bare or g-prefixed) are reserved strictly for page/tab
//     navigation (screen.prevTab / screen.nextTab / page.prev / page.next).
//   - Bare "?" is reserved strictly for Help (app.help).
func TestReservedBindingHygiene(t *testing.T) {
	// TEMPORARY ALLOWLIST — DO NOT ADD NEW ENTRIES.
	// These 6 rows are pre-existing violations on main prior to Builder Wave 1C.
	// Wave 2B removes the legacy designer rows (and their entries here); the
	// remaining terminal-leader and paint entries must be deleted as soon as
	// those modes rebind off "[" / "]".
	legacyAllow := map[string]string{
		"designer:?":        "designer.probe",
		"designer:[":        "designer.frame",
		"designer:]":        "designer.frame",
		"terminal-leader:[": "terminal.scrollBrowse",
		"paint:[":           "paint.cycleBrush",
		"paint:]":           "paint.cycleBrush",
	}

	rules, err := catalog.DefaultBindings()
	if err != nil {
		t.Fatalf("DefaultBindings: %v", err)
	}
	verbs, err := catalog.DefaultVerbs()
	if err != nil {
		t.Fatalf("DefaultVerbs: %v", err)
	}

	// Include any bindings embedded in built-in noun bundles so violations cannot
	// bypass subsystems/catalog/bindings.json.
	nounFiles, err := filepath.Glob(filepath.Join("subsystems", "config", "defaults", "nouns", "*.json"))
	if err != nil {
		t.Fatalf("glob noun bundles: %v", err)
	}
	for _, path := range nounFiles {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var bundle struct {
			Kind     string               `json:"kind"`
			Bindings []values.BindingRule `json:"bindings"`
		}
		if err := json.Unmarshal(raw, &bundle); err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, rule := range bundle.Bindings {
			if rule.NounKind == "" {
				rule.NounKind = bundle.Kind
			}
			rules = append(rules, rule)
		}
	}

	seenLegacy := map[string]bool{}
	checkDiagnostics := func(source string, diag map[string][]catalog.BindingConflict, trackLegacy bool) {
		for _, conflicts := range diag {
			for _, c := range conflicts {
				if c.Kind != catalog.ConflictReservedKey {
					continue
				}
				slot := fmt.Sprintf("%s:%s", c.Mode, strings.Join(c.Keys, " "))
				if wantVerb, allowed := legacyAllow[slot]; allowed && wantVerb == c.Verb {
					if trackLegacy {
						seenLegacy[slot] = true
					}
					continue
				}
				t.Errorf("%s: reserved-key violation on %s (%s -> %s): %s", source, c.RuleID, slot, c.Verb, c.Summary)
			}
		}
	}

	checkDiagnostics("DefaultBindings+nounBundles", catalog.AnalyzeRules(rules, verbs), true)
	checkDiagnostics("Catalog.Open", catalog.AnalyzeConflicts(catalog.New().Open()), false)

	for slot, verb := range legacyAllow {
		if !seenLegacy[slot] {
			t.Errorf("stale legacyAllow entry %q -> %q: the violating binding is gone, delete this allowlist entry", slot, verb)
		}
	}
}
