package values

import (
	_ "embed"
	"fmt"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
)

//go:embed about_changelog.md
var embeddedChangelog string

var (
	buildVersionMu sync.RWMutex
	buildVersion   = "dev"
)

// SetBuildVersion records the build version injected by main/o-release so
// subsystems and the About page report the exact installed release tag.
func SetBuildVersion(v string) {
	buildVersionMu.Lock()
	defer buildVersionMu.Unlock()
	if strings.TrimSpace(v) != "" {
		buildVersion = strings.TrimSpace(v)
	}
}

// BuildVersion returns the active build version string.
func BuildVersion() string {
	buildVersionMu.RLock()
	defer buildVersionMu.RUnlock()
	return buildVersion
}

// ModuleVersion describes one Go module dependency embedded in the binary.
type ModuleVersion struct {
	Path     string `json:"path"`
	Version  string `json:"version"`
	Replaced string `json:"replaced,omitempty"`
}

// AboutInfo is a pure snapshot of build, commit, dependency, and changelog info.
type AboutInfo struct {
	Name      string          `json:"name"`
	Version   string          `json:"version"`
	Commit    string          `json:"commit,omitempty"`
	ShortSHA  string          `json:"shortSha,omitempty"`
	Dirty     bool            `json:"dirty,omitempty"`
	BuiltAt   string          `json:"builtAt,omitempty"`
	GoVersion string          `json:"goVersion"`
	Platform  string          `json:"platform"`
	OfamDeps  []ModuleVersion `json:"ofamDeps,omitempty"`
	CoreDeps  []ModuleVersion `json:"coreDeps,omitempty"`
	Changelog string          `json:"changelog,omitempty"`
}

var coreDepPrefixes = []string{
	"charm.land/bubbletea",
	"charm.land/lipgloss",
	"modernc.org/sqlite",
	"tuios.dev/",
	"go.mitchellh.com/libghostty",
}

// CurrentAbout inspects runtime/debug build metadata and embedded changelog data.
func CurrentAbout() AboutInfo {
	info := AboutInfo{
		Name:      "mtm-next",
		Version:   BuildVersion(),
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
		Changelog: strings.TrimSpace(embeddedChangelog),
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		build := BinaryBuildInfo(bi, info.Version, "")
		info.Version, info.Commit, info.ShortSHA = build.Version, build.Commit, build.ShortSHA
		info.Dirty, info.BuiltAt = build.Dirty, build.BuiltAt
		for _, dep := range build.Deps {
			if strings.HasPrefix(dep.Path, "ofam.dev/") {
				info.OfamDeps = append(info.OfamDeps, dep)
			} else if isCoreDep(dep.Path) {
				info.CoreDeps = append(info.CoreDeps, dep)
			}
		}
	}
	sortModuleVersions(info.OfamDeps)
	sortModuleVersions(info.CoreDeps)
	return info
}

// RunningBuild snapshots process build metadata, including all linked modules.
func RunningBuild(path string) AboutBinaryInfo {
	bi, _ := debug.ReadBuildInfo()
	return BinaryBuildInfo(bi, BuildVersion(), path)
}

// BinaryBuildInfo projects running or installed Go build metadata.
func BinaryBuildInfo(bi *debug.BuildInfo, version, path string) AboutBinaryInfo {
	info := AboutBinaryInfo{Version: version, BinaryPath: path}
	if bi == nil {
		return info
	}
	if (version == "dev" || version == "") && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		info.Version = bi.Main.Version
	}
	for _, setting := range bi.Settings {
		switch setting.Key {
		case "vcs.revision":
			info.Commit = setting.Value
			info.ShortSHA = setting.Value[:min(len(setting.Value), 7)]
		case "vcs.time":
			info.BuiltAt = setting.Value
		case "vcs.modified":
			info.Dirty = setting.Value == "true"
		}
	}
	// The Go tool annotates module builds from dirty checkouts separately
	// from the release version injected by the linker.
	if info.Dirty {
		info.Version = strings.TrimSuffix(info.Version, "+dirty")
	}
	for _, dep := range bi.Deps {
		mv := ModuleVersion{Path: dep.Path, Version: dep.Version}
		if dep.Replace != nil {
			mv.Replaced = strings.TrimSpace(dep.Replace.Path + " " + dep.Replace.Version)
		}
		info.Deps = append(info.Deps, mv)
	}
	sortModuleVersions(info.Deps)
	return info
}

func isCoreDep(path string) bool {
	for _, prefix := range coreDepPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func sortModuleVersions(mods []ModuleVersion) {
	slices.SortFunc(mods, func(a, b ModuleVersion) int {
		return strings.Compare(a.Path, b.Path)
	})
}

// Markdown formats AboutInfo as a clean scannable Markdown page.
func (a AboutInfo) Markdown() string {
	if a.Changelog == "" {
		return a.BuildMarkdown()
	}
	return a.BuildMarkdown() + "---\n\n" + a.Changelog + "\n"
}

// BuildMarkdown formats build identity and dependencies.
func (a AboutInfo) BuildMarkdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s %s\n\n", a.Name, a.Version)
	commit := a.ShortSHA
	if commit == "" {
		commit = "unknown"
	} else if a.Commit != "" && a.Commit != a.ShortSHA {
		commit = a.ShortSHA + " (`" + a.Commit + "`)"
	}
	if a.Dirty {
		commit += " **[dirty]**"
	}
	b.WriteString("## Build\n\n")
	fmt.Fprintf(&b, "- **Version:** `%s`\n", a.Version)
	fmt.Fprintf(&b, "- **Commit SHA:** %s\n", commit)
	if a.BuiltAt != "" {
		fmt.Fprintf(&b, "- **Built At:** `%s`\n", a.BuiltAt)
	}
	fmt.Fprintf(&b, "- **Go Toolchain:** `%s`\n", a.GoVersion)
	fmt.Fprintf(&b, "- **Platform:** `%s`\n\n", a.Platform)

	b.WriteString("## ofam Dependencies\n\n")
	if len(a.OfamDeps) == 0 {
		b.WriteString("_No ofam.dev module dependencies embedded in this build._\n\n")
	} else {
		b.WriteString("| Module | Version |\n| --- | --- |\n")
		for _, dep := range a.OfamDeps {
			ver := dep.Version
			if dep.Replaced != "" {
				ver += " -> " + dep.Replaced
			}
			fmt.Fprintf(&b, "| `%s` | `%s` |\n", dep.Path, ver)
		}
		b.WriteString("\n")
	}

	if len(a.CoreDeps) > 0 {
		b.WriteString("## Core Runtime Dependencies\n\n")
		b.WriteString("| Module | Version |\n| --- | --- |\n")
		for _, dep := range a.CoreDeps {
			fmt.Fprintf(&b, "| `%s` | `%s` |\n", dep.Path, dep.Version)
		}
		b.WriteString("\n")
	}

	return b.String()
}
