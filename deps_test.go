package mtmnext_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const (
	mod       = "ofam.dev/mtm-next"
	ochazuke  = "ofam.dev/ochazuke"
	sqlite    = "modernc.org/sqlite"
	bubbletea = "charm.land/bubbletea/v2"
)

type pkgError struct {
	Err string `json:"Err"`
}

type pkgInfo struct {
	ImportPath   string     `json:"ImportPath"`
	Standard     bool       `json:"Standard"`
	Imports      []string   `json:"Imports"`
	TestImports  []string   `json:"TestImports"`
	XTestImports []string   `json:"XTestImports"`
	Deps         []string   `json:"Deps"`
	Incomplete   bool       `json:"Incomplete"`
	Error        *pkgError  `json:"Error"`
	DepsErrors   []pkgError `json:"DepsErrors"`
}

func runGoList(t *testing.T, args ...string) []pkgInfo {
	t.Helper()
	cmd := exec.Command("go", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %s failed: %v\nstderr: %s", strings.Join(args, " "), err, stderr.String())
	}
	var pkgs []pkgInfo
	dec := json.NewDecoder(&stdout)
	for {
		var p pkgInfo
		err := dec.Decode(&p)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode go %s output: %v", strings.Join(args, " "), err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// policy states what a package may import outside the standard library.
type policy struct {
	// allow lists the exact non-stdlib import paths the package and its
	// tests may import directly.
	allow []string
	// allowTests adds imports for internal and external test packages.
	allowTests []string
	// forbidDeps lists substrings no transitive dependency may contain.
	forbidDeps []string
}

// Bubble Tea, and the Ochazuke adapter that owns it, stay out of every
// foundation package, direct or transitive.
var noTea = []string{"bubbletea", ochazuke + "/tea"}

// noUI keeps a package free of every UI layer, not only Bubble Tea.
var noUI = append([]string{"lipgloss", ochazuke + "/ui", ochazuke + "/widgets", ochazuke + "/buffer"}, noTea...)

// Horizontal peers share only values and the standard library.
var horizontalPeerPolicy = policy{
	allow:      []string{mod + "/subsystems/values"},
	forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
}

const externalDrivers = mod + "/ext/"

// Each driver has explicit importers. Ownership is by exact package path.
var extOwners = map[string][]string{
	externalDrivers + "files":       {mod + "/subsystems/ui"},
	externalDrivers + "git":         {mod + "/subsystems/filesystem"},
	externalDrivers + "exec":        {mod + "/subsystems/filesystem", mod + "/subsystems/aitools", mod + "/subsystems/shellio"},
	externalDrivers + "extensions":  {mod + "/subsystems/extensions"},
	externalDrivers + "daemon":      {mod + "/subsystems/terminal"},
	externalDrivers + "transcripts": {mod + "/subsystems/activity"},
	externalDrivers + "sqlite":      {mod + "/subsystems/records"},
	externalDrivers + "http":        {mod + "/subsystems/serving"},
	externalDrivers + "bubbletea":   {mod + "/cmd/mtm-next"},
	externalDrivers + "clipboard":   {mod + "/cmd/mtm-next"},
}
var policies = map[string]policy{
	mod + "/subsystems/values": {
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/viewtree": {
		allow:      []string{mod + "/subsystems/values", ochazuke + "/core", ochazuke + "/ui"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite}, noTea...),
	},
	mod + "/subsystems/records": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/caching", mod + "/subsystems/search",
			mod + "/data", externalDrivers + "sqlite", ochazuke + "/core", ochazuke + "/query",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/activity": {
		// panesearch masks the secrets a session log can hold.
		allow:      []string{mod + "/subsystems/values", externalDrivers + "transcripts", mod + "/panesearch"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/catalog": {
		allow:      []string{mod + "/subsystems/values", mod + "/defaults/verbs", mod + "/defaults/routes", ochazuke + "/core", ochazuke + "/expr"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/actions": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/capabilities", ochazuke + "/trie", ochazuke + "/expr"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite}, noUI...),
	},
	mod + "/subsystems/ui": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/viewtree", mod + "/defaults/pages", mod + "/internal/config", mod + "/internal/markdown", externalDrivers + "files", ochazuke + "/core", ochazuke + "/expr", ochazuke + "/layout", ochazuke + "/ui", "github.com/charmbracelet/x/ansi"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems/rendering"}, noTea...),
	},
	mod + "/subsystems/rendering": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/viewtree", ochazuke + "/layout", ochazuke + "/ui", ochazuke + "/buffer", "github.com/charmbracelet/x/ansi"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems/ui", mod + "/data", sqlite}, noTea...),
	},
	mod + "/subsystems/registry": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/config": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/catalog", mod + "/subsystems/records",
			mod + "/subsystems/ui", mod + "/subsystems/events", mod + "/subsystems/search",
			mod + "/subsystems/filesystem",                                                           // Config reads the canonical handler JSON base.
			mod + "/subsystems/extensions",                                                           // Config reads declarative extension bundles.
			mod + "/defaults/reference", mod + "/defaults/routes", mod + "/data", ochazuke + "/expr", // Config evaluates declarative route guards.
		},
		allowTests: []string{mod + "/defaults/verbs", ochazuke + "/core"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noTea...),
	},
	// The runtime peers exchange values. The terminal daemon adapter uses
	// the existing daemon client, which still brings its server dependencies.
	mod + "/subsystems/terminal": {
		allow: []string{mod + "/subsystems/values", externalDrivers + "daemon", mod + "/internal/terminalkeys"},
		// The integration test starts a real daemon and seeds its PTY.
		allowTests: []string{mod + "/daemon"},
		forbidDeps: append([]string{mod + "/app", mod + "/subsystems/records", mod + "/subsystems/ui", mod + "/subsystems/rendering"}, noTea...),
	},
	mod + "/subsystems/decks": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/search",
			mod + "/subsystems/messaging", mod + "/subsystems/events",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", externalDrivers, sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/messaging": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/filesystem": {
		allow:      []string{mod + "/subsystems/values", externalDrivers + "git", externalDrivers + "exec", "golang.org/x/mod/modfile"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	externalDrivers + "files": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "git": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "exec": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "extensions": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	mod + "/subsystems/extensions": {
		allow:      []string{mod + "/subsystems/values", externalDrivers + "extensions"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	externalDrivers + "daemon": {
		allow:      []string{mod + "/daemon"},
		forbidDeps: append([]string{mod + "/app", mod + "/mcpui", mod + "/subsystems"}, noTea...),
	},
	externalDrivers + "transcripts": {
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/subsystems"}, noUI...),
	},
	externalDrivers + "sqlite": {
		allow:      []string{mod + "/data"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems"}, noUI...),
	},
	externalDrivers + "http": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "clipboard": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	mod + "/subsystems/clipboard": horizontalPeerPolicy,
	externalDrivers + "bubbletea": {
		allow:      []string{bubbletea, ochazuke + "/tea"},
		forbidDeps: []string{mod},
	},
	mod + "/subsystems/aitools": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/filesystem", mod + "/setup", externalDrivers + "exec"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/serving": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/decks", mod + "/subsystems/checklists", mod + "/subsystems/webproto", externalDrivers + "http"},
		allowTests: []string{mod + "/subsystems", mod + "/data"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/caching":       horizontalPeerPolicy,
	mod + "/subsystems/scheduling":    horizontalPeerPolicy,
	mod + "/subsystems/capabilities":  horizontalPeerPolicy,
	mod + "/subsystems/notifications": horizontalPeerPolicy,
	mod + "/subsystems/navigation":    horizontalPeerPolicy,
	mod + "/subsystems/events":        horizontalPeerPolicy,
	mod + "/subsystems/search":        horizontalPeerPolicy,
	mod + "/subsystems/steps":         horizontalPeerPolicy,
	mod + "/subsystems/todo":          horizontalPeerPolicy,
	mod + "/subsystems/webproto":      horizontalPeerPolicy,
	mod + "/subsystems/promptfeed":    horizontalPeerPolicy,
	mod + "/subsystems/checklists": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/search", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems", mod + "/subsystems/config"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/refiner": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/messaging", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems", mod + "/subsystems/config", mod + "/subsystems/records"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/queue": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems", mod + "/subsystems/config", mod + "/subsystems/records"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/pipeline": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/events"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/reminders": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems/config", mod + "/subsystems/records"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/shellio": {
		allow:      []string{externalDrivers + "exec"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/sysstats": {
		allow:      []string{mod + "/subsystems/values", "golang.org/x/sys/unix"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/panehost": {
		allow: []string{
			mod + "/data",
			mod + "/internal/config",
			mod + "/panesearch",
			ochazuke + "/core",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/daemon", mod + "/subsystems"}, noTea...),
	},
	mod + "/daemon": {
		allow: []string{
			mod + "/contextitems",
			mod + "/data",
			mod + "/harness",
			mod + "/internal/config",
			mod + "/journey",
			mod + "/mdweb",
			mod + "/panehost",
			mod + "/panesearch",
			mod + "/ptyhost",
			ochazuke + "/core",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems"}, noTea...),
	},
	// Transcript analysis is pure: the daemon does its reading and writing.
	mod + "/journey": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	mod + "/setup": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	mod + "/cmd/mtm-next": {
		allow: []string{
			mod + "/contextitems",
			mod + "/daemon",
			mod + "/data",
			mod + "/internal/config",
			mod + "/panehost",
			mod + "/panesearch",
			mod + "/setup",
			mod + "/subsystems",
			mod + "/subsystems/catalog",
			mod + "/subsystems/clipboard",
			mod + "/subsystems/config",
			mod + "/subsystems/filesystem",
			mod + "/subsystems/records",
			mod + "/subsystems/serving",
			mod + "/subsystems/terminal",
			mod + "/subsystems/decks",
			mod + "/subsystems/sysstats",
			mod + "/subsystems/values",
			ochazuke + "/core",
			ochazuke + "/ui", // The trial launcher draws its picker before any app runtime exists.
			ochazuke + "/widgets/input",
			ochazuke + "/widgets/picker",
			externalDrivers + "bubbletea",
			externalDrivers + "clipboard",
		},
		forbidDeps: []string{mod + "/app", mod + "/views", mod + "/mcpui"},
	},
	mod + "/subsystems": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/viewtree",
			mod + "/subsystems/records", mod + "/subsystems/catalog", mod + "/subsystems/activity",
			mod + "/subsystems/actions", mod + "/subsystems/ui", mod + "/subsystems/rendering",
			mod + "/subsystems/registry", mod + "/subsystems/config",
			mod + "/subsystems/messaging", mod + "/subsystems/filesystem",
			mod + "/subsystems/extensions", mod + "/subsystems/clipboard",
			mod + "/subsystems/aitools", mod + "/subsystems/serving",
			mod + "/subsystems/decks", mod + "/subsystems/checklists", mod + "/subsystems/events",
			mod + "/subsystems/navigation", mod + "/subsystems/notifications", mod + "/subsystems/scheduling",
			mod + "/subsystems/queue", mod + "/subsystems/refiner", mod + "/subsystems/shellio",
			mod + "/subsystems/pipeline", mod + "/subsystems/steps", mod + "/subsystems/todo", mod + "/subsystems/webproto", mod + "/subsystems/promptfeed",
			mod + "/data", mod + "/harness", // Local harness and model discovery API.
		},
		allowTests: []string{mod + "/daemon", mod + "/subsystems/terminal"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noTea...),
	},
}

func TestDependencyBoundaries(t *testing.T) {
	pkgs := runGoList(t, "list", "-json", "./...")

	// Standard-library membership, including everything tests pull in.
	std := map[string]bool{}
	for _, p := range runGoList(t, "list", "-deps", "-test", "-json", "./...") {
		if p.Standard {
			std[p.ImportPath] = true
		}
	}

	byPath := map[string]pkgInfo{}
	for _, p := range pkgs {
		if p.Error != nil {
			t.Fatalf("package %s error: %s", p.ImportPath, p.Error.Err)
		}
		if p.Incomplete || len(p.DepsErrors) > 0 {
			t.Fatalf("package %s has incomplete metadata or deps errors: %+v", p.ImportPath, p.DepsErrors)
		}
		byPath[p.ImportPath] = p
	}
	for path := range policies {
		if _, ok := byPath[path]; !ok {
			t.Errorf("package policy for %q has no matching package", path)
		}
	}

	for _, p := range pkgs {
		pol, governed := policies[p.ImportPath]
		if !governed {
			for _, namespace := range []string{"subsystems", "cmd", "ext"} {
				base := mod + "/" + namespace
				if p.ImportPath == base || strings.HasPrefix(p.ImportPath, base+"/") {
					t.Errorf("package %q is missing a dependency policy", p.ImportPath)
				}
			}
			continue
		}
		for kind, list := range map[string][]string{"Imports": p.Imports, "TestImports": p.TestImports, "XTestImports": p.XTestImports} {
			for _, imp := range list {
				if imp == "C" {
					t.Errorf("%s %s imports the cgo pseudo-package", p.ImportPath, kind)
				}
				if imp == p.ImportPath || std[imp] { // xtests import their own package
					continue
				}
				allowedInTest := kind != "Imports" && slices.Contains(pol.allowTests, imp)
				if !slices.Contains(pol.allow, imp) && !allowedInTest {
					t.Errorf("%s %s %q is outside its allowlist %v", p.ImportPath, kind, imp, pol.allow)
				}
			}
		}
		for _, dep := range p.Deps {
			for _, f := range pol.forbidDeps {
				if strings.Contains(dep, f) {
					t.Errorf("%s has forbidden transitive dependency %q", p.ImportPath, dep)
				}
			}
		}
	}
}

// TestExtBoundary enforces exact ownership across every package in the
// module, including both forms of Go test package.
func TestExtBoundary(t *testing.T) {
	found := make(map[string]bool)
	for _, pkg := range runGoList(t, "list", "-json", "./...") {
		found[pkg.ImportPath] = true
		if strings.HasPrefix(pkg.ImportPath, externalDrivers) && len(extOwners[pkg.ImportPath]) == 0 {
			t.Errorf("external driver %q has no designated owner", pkg.ImportPath)
		}
		for _, imports := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
			for _, dependency := range imports {
				if !extImportAllowed(pkg.ImportPath, dependency) {
					t.Errorf("%s imports external driver %q, whose only owners are %v",
						pkg.ImportPath, dependency, extOwners[dependency])
				}
			}
		}
	}
	for driver, owners := range extOwners {
		if !found[driver] {
			t.Errorf("external driver %q is missing from go list", driver)
		}
		for _, owner := range owners {
			if !found[owner] {
				t.Errorf("owner %q of external driver %q does not exist", owner, driver)
			}
		}
	}

	t.Run("exact ownership", func(t *testing.T) {
		for _, tc := range []struct {
			name, importer, driver string
			allowed                bool
		}{
			{"filesystem owns git", "/subsystems/filesystem", "git", true},
			{"AI tools own exec", "/subsystems/aitools", "exec", true},
			{"entrypoint hosts Bubble Tea", "/cmd/mtm-next", "bubbletea", true},
			{"values", "/subsystems/values", "git", false},
			{"sibling subsystem", "/subsystems/terminal", "git", false},
			{"subsystems root", "/subsystems", "git", false},
			{"runtime does not host Bubble Tea", "/subsystems", "bubbletea", false},
			{"other driver", "/ext/git", "exec", false},
			{"owner subpackage", "/subsystems/filesystem/internal", "git", false},
			{"driver subpackage", "/subsystems/filesystem", "git/internal", false},
			{"unregistered driver", "/subsystems/filesystem", "new-driver", false},
		} {
			if got := extImportAllowed(mod+tc.importer, externalDrivers+tc.driver); got != tc.allowed {
				t.Errorf("%s: allowed = %t, want %t", tc.name, got, tc.allowed)
			}
		}
	})
}

func extImportAllowed(importer, dependency string) bool {
	return !strings.HasPrefix(dependency, externalDrivers) || slices.Contains(extOwners[dependency], importer)
}
