package filesystem

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/mod/modfile"
	"ofam.dev/mtm-next/ext/git"
	"ofam.dev/mtm-next/subsystems/values"
)

type RevisionDiff struct {
	PreviousTag    string
	Count          int
	Before, After  map[string][]byte
	Commits, Fixes []values.AboutCommit
}

// CompareRevisions reads only the requested paths that changed between revisions.
func CompareRevisions(ctx context.Context, dir, from, to string, paths []string) (RevisionDiff, error) {
	snapshot, err := git.CompareRevisions(ctx, dir, from, to, paths)
	if err != nil {
		return RevisionDiff{}, err
	}
	result := RevisionDiff{
		PreviousTag: snapshot.PreviousTag, Count: snapshot.Count,
		Before: snapshot.Files.Before, After: snapshot.Files.After,
	}
	for _, row := range snapshot.Commits {
		result.Commits = append(result.Commits, revisionCommit(row))
	}
	for _, row := range snapshot.Fixes {
		result.Fixes = append(result.Fixes, revisionCommit(row))
	}
	return result, nil
}

func revisionCommit(row git.LogEntry) values.AboutCommit {
	return values.AboutCommit{ShortSHA: row.ShortSHA, SHA: row.SHA, Author: row.Author, Date: row.Date, Subject: row.Subject}
}

// ModuleRequirements parses version and replacement directives from a go.mod blob.
func ModuleRequirements(blob []byte) ([]values.ModuleVersion, error) {
	if blob == nil {
		return nil, nil
	}
	file, err := modfile.Parse("go.mod", blob, nil)
	if err != nil {
		return nil, fmt.Errorf("parse go.mod: %w", err)
	}
	replacements := map[[2]string]string{}
	for _, r := range file.Replace {
		replacements[[2]string{r.Old.Path, r.Old.Version}] = strings.TrimSpace(r.New.Path + " " + r.New.Version)
	}
	modules := make([]values.ModuleVersion, 0, len(file.Require))
	for _, req := range file.Require {
		r := req.Mod
		replace := replacements[[2]string{r.Path, r.Version}]
		if replace == "" {
			replace = replacements[[2]string{r.Path, ""}]
		}
		modules = append(modules, values.ModuleVersion{Path: r.Path, Version: r.Version, Replaced: replace})
	}
	return modules, nil
}
