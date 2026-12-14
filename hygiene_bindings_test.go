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
	// These rows are pre-existing violations on main prior to Builder Wave 1C.
	// The remaining paint entries must be deleted as soon as
	// those modes rebind off "[" / "]".
	legacyAllow := map[string]string{
		"paint:[": "paint.cycleBrush",
		"paint:]": "paint.cycleBrush",
	}

	rules, err := catalog.DefaultBindings()
	if err != nil {
		t.Fatalf("DefaultBindings: %v", err)
	}
	verbs, err := catalog.DefaultVerbs()
	if err != nil {
		t.Fatalf("DefaultVerbs: %v", err)
	}

	rules = append(rules, nounBundleBindings(t)...)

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

// nounBundleBindings returns the bindings embedded in built-in noun bundles,
// so a rule cannot bypass a gate by living outside catalog/bindings.json.
func nounBundleBindings(t *testing.T) []values.BindingRule {
	t.Helper()
	var rules []values.BindingRule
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
	return rules
}

// TestEnterNeverRoutesOutOfOverlays is the static half of the overlay Enter
// invariant: every default Enter row that runs route.open is guarded by
// !facts.overlay, so Enter inside a modal or picker can never navigate away.
func TestEnterNeverRoutesOutOfOverlays(t *testing.T) {
	rules, err := catalog.DefaultBindings()
	if err != nil {
		t.Fatalf("DefaultBindings: %v", err)
	}
	checked := 0
	for _, rule := range append(rules, nounBundleBindings(t)...) {
		if rule.Unbind || rule.Verb != "route.open" || len(rule.Keys) != 1 || rule.Keys[0] != "enter" {
			continue
		}
		checked++
		if !strings.Contains(rule.When, "!facts.overlay") {
			t.Errorf("%s enter -> route.open (mode %q) has when %q; it must include !facts.overlay", rule.NounKind, rule.Mode, rule.When)
		}
	}
	if checked == 0 {
		t.Fatal("found no enter -> route.open rows; the gate is checking nothing")
	}
}

func TestCtrlWWindowPrefixHygiene(t *testing.T) {
	rules, err := catalog.DefaultBindings()
	if err != nil {
		t.Fatal(err)
	}
	const setting = "keys.ctrlWWindowPrefix"
	for _, rule := range append(rules, nounBundleBindings(t)...) {
		if rule.Unbind || len(rule.Keys) == 0 || rule.Keys[0] != "ctrl+w" {
			continue
		}
		if len(rule.Keys) == 1 {
			if rule.NounKind == "text" && rule.Mode == "insert" && rule.Verb == "text.killWordBack" {
				continue
			}
			// An opt-in region capture guarded by the active overlay cannot
			// claim the window prefix in the workspace outside that overlay.
			if rule.NounKind == "region" && rule.Mode != "" && rule.Capture && rule.When == "facts.overlay" {
				continue
			}
			if rule.IfSetting != "!"+setting {
				t.Errorf("bare Ctrl+W for %s competes with the window prefix", rule.Verb)
			}
			continue
		}
		if rule.IfSetting != setting {
			t.Errorf("window chord %v for %s bypasses its setting", rule.Keys, rule.Verb)
		}
	}
}
