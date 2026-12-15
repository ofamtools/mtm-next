package exec

import (
	"context"
	"debug/buildinfo"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func siblingBinaryName(name string) string {
	switch name {
	case "mtm-next":
		return "mtm"
	case "mtm":
		return "mtm-next"
	default:
		return ""
	}
}

func resolveNamedBinary(name, homeBin string, lookPath func(string) (string, error), stat func(string) (os.FileInfo, error)) (string, bool) {
	if name == "" {
		return "", false
	}
	if homeBin != "" {
		cand := filepath.Join(homeBin, name)
		if info, err := stat(cand); err == nil && !info.IsDir() {
			return cand, true
		}
	}
	if lookPath != nil {
		if found, err := lookPath(name); err == nil && found != "" {
			return found, true
		}
	}
	return "", false
}

// ResolveUpgradeBinary locates the binary to exec on app.upgrade, seamlessly
// supporting re-execing the same binary OR switching between mtm-next and mtm
// (explicitly or when the installed binary name changed).
func ResolveUpgradeBinary(requested, currentExe, homeBin string, lookPath func(string) (string, error), stat func(string) (os.FileInfo, error)) (target string, switchedName bool, err error) {
	req := strings.TrimSpace(requested)
	curBase := filepath.Base(currentExe)

	// Explicit path (contains path separator).
	if req != "" && req != "auto" && strings.ContainsRune(req, filepath.Separator) {
		abs, absErr := filepath.Abs(req)
		if absErr != nil {
			return "", false, absErr
		}
		info, statErr := stat(abs)
		if statErr != nil || info.IsDir() {
			return "", false, fmt.Errorf("upgrade binary %q not found", abs)
		}
		return abs, filepath.Base(abs) != curBase, nil
	}

	// Explicit binary name (e.g. "mtm" or "mtm-next").
	if req != "" && req != "auto" {
		if found, ok := resolveNamedBinary(req, homeBin, lookPath, stat); ok {
			return found, filepath.Base(found) != curBase, nil
		}
		return "", false, fmt.Errorf("upgrade binary %q not found in ~/bin or PATH", req)
	}

	// Auto mode: prefer the latest installed copy of our current binary name,
	// then currentExe itself, then fall back to the sibling name (mtm <-> mtm-next)
	// in case the installed binary switched names.
	if found, ok := resolveNamedBinary(curBase, homeBin, lookPath, stat); ok {
		return found, false, nil
	}
	if currentExe != "" {
		if info, statErr := stat(currentExe); statErr == nil && !info.IsDir() {
			return currentExe, false, nil
		}
	}
	if sib := siblingBinaryName(curBase); sib != "" {
		if found, ok := resolveNamedBinary(sib, homeBin, lookPath, stat); ok {
			return found, true, nil
		}
	}
	return "", false, fmt.Errorf("could not locate %q or sibling binary for upgrade", curBase)
}

// ReadBuildInfo obtains embedded Go metadata and, for the same application,
// obtains a linked version which is unavailable in Main.Version.
func ReadBuildInfo(ctx context.Context, path, appModule string) (*buildinfo.BuildInfo, string, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	version := info.Main.Version
	if version != "" && version != "(devel)" {
		return info, version, nil
	}
	if info.Main.Path != appModule {
		return info, "dev", nil
	}
	// Prefer the build setting when present. This keeps version discovery
	// subprocess-free for releases that embed their linker flags.
	for _, setting := range info.Settings {
		if setting.Key == "-ldflags" {
			for _, flag := range strings.Fields(setting.Value) {
				if linked, ok := strings.CutPrefix(flag, "main.Version="); ok {
					if linked = strings.Trim(linked, "\"'"); linked != "" {
						return info, linked, nil
					}
				}
			}
		}
	}
	versionCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if out, err := RunContext(versionCtx, []string{path, "--version"}); err == nil {
		name, v, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
		if (name == "mtm-next" || name == "mtm") && len(strings.Fields(v)) == 1 {
			return info, strings.TrimSpace(v), nil
		}
	}
	return info, "dev", nil
}
