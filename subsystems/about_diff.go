package subsystems

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

var aboutCatalogs = []struct {
	category string
	paths    []string
}{
	{"Nouns", []string{"data/nouns"}},
	{"Pages", []string{"subsystems/ui/pages"}},
	{"Verbs", []string{"subsystems/catalog/verbs.json"}},
	{"Keybindings", []string{"subsystems/catalog/bindings.json"}},
	{"Settings", []string{"subsystems/config/defaults/settings.json"}},
	{"Views & Templates", []string{"subsystems/config/defaults/views.json", "subsystems/config/defaults/templates.json"}},
	{"Themes", []string{"subsystems/config/defaults/themes.json"}},
}

func aboutRepoCandidates(configured, executable, installed string) []string {
	if configured = strings.TrimSpace(configured); configured != "" {
		if strings.HasPrefix(configured, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				configured = filepath.Join(home, configured[2:])
			}
		}
		return []string{configured}
	}
	var dirs []string
	if cwd, err := os.Getwd(); err == nil {
		dirs = append(dirs, cwd)
	}
	for _, binary := range []string{executable, installed} {
		if binary == "" {
			continue
		}
		dirs = append(dirs, filepath.Dir(binary))
		if real, err := filepath.EvalSymlinks(binary); err == nil {
			dirs = append(dirs, filepath.Dir(real))
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "proj", "mtm-next"))
	}
	return dirs
}

func collectAboutDiff(ctx context.Context, running, installed values.AboutBinaryInfo, repos []string) values.AboutDiff {
	sameRevision := running.Commit != "" && running.Commit == installed.Commit
	sameVersion := strings.TrimPrefix(running.Version, "v") == strings.TrimPrefix(installed.Version, "v")
	diff := values.AboutDiff{
		Running: running, Installed: installed,
		UpToDate: sameRevision && sameVersion &&
			running.Dirty == installed.Dirty && running.BuiltAt == installed.BuiltAt,
	}
	if installed.Version != "" && !diff.UpToDate {
		diff.Changes = values.DiffModuleVersions(running.Deps, installed.Deps)
	}
	if running.Commit == "" || installed.Commit == "" {
		return diff
	}
	from, to := running.Commit, installed.Commit
	if sameRevision {
		from = ""
	}
	gitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	paths := []string{"go.mod"}
	for _, catalog := range aboutCatalogs {
		paths = append(paths, catalog.paths...)
	}
	seen := map[string]bool{}
	for _, dir := range repos {
		if seen[dir] || gitCtx.Err() != nil {
			continue
		}
		seen[dir] = true
		revisions, err := filesystem.CompareRevisions(gitCtx, dir, from, to, paths)
		if err != nil {
			continue
		}
		diff.FromLabel, diff.ToLabel = running.Label(), installed.Label()
		if sameRevision {
			diff.FromLabel = revisions.PreviousTag
		} else {
			diff.AheadCount = revisions.Count
		}
		diff.Commits = revisions.Commits
		diff.TotalCommits = revisions.Count
		diff.Changes = appendAboutRevisionChanges(diff.Changes, revisions)
		break
	}
	return diff
}

func appendAboutRevisionChanges(changes []values.AboutChangeItem, revisions filesystem.RevisionDiff) []values.AboutChangeItem {
	for _, catalog := range aboutCatalogs {
		oldFiles := aboutCatalogFiles(revisions.Before, catalog.paths)
		newFiles := aboutCatalogFiles(revisions.After, catalog.paths)
		changes = append(changes, values.DiffCatalogJSON(catalog.category, oldFiles, newFiles)...)
	}
	oldDeps, beforeErr := filesystem.ModuleRequirements(revisions.Before["go.mod"])
	newDeps, afterErr := filesystem.ModuleRequirements(revisions.After["go.mod"])
	if beforeErr == nil && afterErr == nil {
		for _, dep := range values.DiffModuleVersions(oldDeps, newDeps) {
			if !slices.Contains(changes, dep) {
				changes = append(changes, dep)
			}
		}
	}
	for _, fix := range revisions.Fixes {
		changes = append(changes, values.AboutChangeItem{
			Change: "fixed", Category: "Commits", Item: fix.ShortSHA, Detail: fix.Subject,
		})
	}
	return changes
}

func aboutCatalogFiles(files map[string][]byte, paths []string) map[string][]byte {
	selected := map[string][]byte{}
	for file, blob := range files {
		if slices.Contains(paths, file) || slices.Contains(paths, path.Dir(file)) {
			selected[file] = blob
		}
	}
	return selected
}
