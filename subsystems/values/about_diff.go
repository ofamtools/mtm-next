package values

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// AboutBinaryInfo holds the build metadata of an executable.
type AboutBinaryInfo struct {
	Version, Commit, ShortSHA, BuiltAt, BinaryPath string
	Dirty                                          bool
	Deps                                           []ModuleVersion
}

type AboutChangeItem struct {
	Change, Category, Item, Detail string
}

type AboutCommit struct {
	ShortSHA, SHA, Subject, Author, Date string
}

type AboutDiff struct {
	Running, Installed AboutBinaryInfo
	FromLabel, ToLabel string
	UpToDate           bool
	AheadCount         int
	TotalCommits       int
	Changes            []AboutChangeItem
	Commits            []AboutCommit
}

// DiffCatalogJSON compares catalog entries across the touched files on each side.
func DiffCatalogJSON(category string, oldFiles, newFiles map[string][]byte) []AboutChangeItem {
	before := indexAboutCatalog(category, oldFiles)
	after := indexAboutCatalog(category, newFiles)
	var changes []AboutChangeItem
	for _, id := range aboutUnion(before, after) {
		compareAboutCatalogEntries(&changes, category, id, before[id], after[id])
	}
	return changes
}

func compareAboutCatalogEntries(changes *[]AboutChangeItem, category, id string, before, after []any) {
	// A binding identity can occur on multiple rows with different guards.
	// Match exact rows first so deleting one doesn't change its siblings.
	if len(before) > 1 || len(after) > 1 {
		unmatched := make([]any, 0, len(before))
		after = slices.Clone(after)
		for _, old := range before {
			index := slices.IndexFunc(after, func(next any) bool { return reflect.DeepEqual(old, next) })
			if index >= 0 {
				after = slices.Delete(after, index, index+1)
			} else {
				unmatched = append(unmatched, old)
			}
		}
		before = unmatched
	}
	count := max(len(before), len(after))
	for i := range count {
		item := id
		if count > 1 {
			item = fmt.Sprintf("%s [%d]", id, i+1)
		}
		switch {
		case i >= len(before):
			*changes = append(*changes, AboutChangeItem{"added", category, item, aboutEntryDetail(after[i])})
		case i >= len(after):
			*changes = append(*changes, AboutChangeItem{"removed", category, item, aboutEntryDetail(before[i])})
		default:
			compareAboutFields(changes, category, item, before[i], after[i])
		}
	}
}

func indexAboutCatalog(category string, files map[string][]byte) map[string][]any {
	items := map[string][]any{}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		var tree any
		dec := json.NewDecoder(bytes.NewReader(files[path]))
		dec.UseNumber()
		if dec.Decode(&tree) != nil {
			continue
		}
		entries, isList := tree.([]any)
		if !isList {
			entries = []any{tree}
		}
		for i, entry := range entries {
			obj, _ := entry.(map[string]any)
			id := aboutCatalogID(category, obj)
			if id == "" {
				id = path
				if isList {
					id = fmt.Sprintf("%s[%d]", path, i+1)
				}
			}
			// View and template IDs belong to separate catalogs.
			if category == "Views & Templates" {
				if strings.HasSuffix(path, "templates.json") {
					id = "template " + id
				} else {
					id = "view " + id
				}
			}
			items[id] = append(items[id], entry)
		}
	}
	return items
}

func aboutCatalogID(category string, obj map[string]any) string {
	fields := []string{"id"}
	switch category {
	case "Nouns":
		fields = []string{"kind"}
	case "Settings":
		fields = []string{"key"}
	case "Themes":
		fields = []string{"name", "id"}
	case "Keybindings":
		fields = []string{"nounKind", "mode", "keys", "verb"}
		if obj["keys"] == nil {
			fields[2] = "class"
		}
		parts := make([]string, 0, len(fields))
		for _, field := range fields {
			value := obj[field]
			if s, ok := value.(string); ok {
				parts = append(parts, s)
			} else if value == nil {
				parts = append(parts, "*")
			} else {
				parts = append(parts, aboutJSON(value))
			}
		}
		return strings.Join(parts, " · ")
	}
	for _, field := range fields {
		if id, ok := obj[field].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

func aboutUnion[V any](a, b map[string]V) []string {
	keys := make(map[string]V, len(a)+len(b))
	maps.Copy(keys, a)
	maps.Copy(keys, b)
	return slices.Sorted(maps.Keys(keys))
}

func aboutJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func aboutEntryDetail(value any) string {
	obj, _ := value.(map[string]any)
	if v, ok := obj["value"]; ok {
		return "default " + aboutJSON(v)
	}
	if description, ok := obj["description"].(string); ok && description != "" {
		return description
	}
	return aboutJSON(value)
}

func compareAboutFields(changes *[]AboutChangeItem, category, item string, old, next any) {
	if reflect.DeepEqual(old, next) {
		return
	}
	oldObj, oldOK := old.(map[string]any)
	newObj, newOK := next.(map[string]any)
	if oldOK && newOK {
		compareAboutObjects(changes, category, item, oldObj, newObj)
		return
	}
	oldList, oldOK := old.([]any)
	newList, newOK := next.([]any)
	if oldOK && newOK {
		for _, field := range []string{"id", "name", "kind", "key"} {
			a, orderA, okA := aboutNamedEntries(oldList, field)
			b, orderB, okB := aboutNamedEntries(newList, field)
			if !okA || !okB {
				continue
			}
			compareAboutObjects(changes, category, item, a, b)
			commonA := slices.DeleteFunc(orderA, func(k string) bool { _, ok := b[k]; return !ok })
			commonB := slices.DeleteFunc(orderB, func(k string) bool { _, ok := a[k]; return !ok })
			if !slices.Equal(commonA, commonB) {
				*changes = append(*changes, AboutChangeItem{"changed", category, item + " · order", aboutWasNow(aboutJSON(commonA), aboutJSON(commonB))})
			}
			return
		}
	}
	*changes = append(*changes, AboutChangeItem{"changed", category, item, aboutWasNow(aboutJSON(old), aboutJSON(next))})
}

func compareAboutObjects(changes *[]AboutChangeItem, category, item string, old, next map[string]any) {
	for _, key := range aboutUnion(old, next) {
		a, was := old[key]
		b, now := next[key]
		property := item + " · " + key
		switch {
		case !was:
			*changes = append(*changes, AboutChangeItem{"added", category, property, aboutJSON(b)})
		case !now:
			*changes = append(*changes, AboutChangeItem{"removed", category, property, aboutJSON(a)})
		default:
			compareAboutFields(changes, category, property, a, b)
		}
	}
}

func aboutNamedEntries(entries []any, field string) (map[string]any, []string, bool) {
	items := make(map[string]any, len(entries))
	order := make([]string, 0, len(entries))
	for _, entry := range entries {
		obj, _ := entry.(map[string]any)
		id, _ := obj[field].(string)
		if _, exists := items[id]; id == "" || exists {
			return nil, nil, false
		}
		items[id] = entry
		order = append(order, id)
	}
	return items, order, true
}

func aboutWasNow(old, next string) string { return "was " + old + "; now " + next }

func DiffModuleVersions(oldDeps, newDeps []ModuleVersion) []AboutChangeItem {
	before := make(map[string]ModuleVersion, len(oldDeps))
	after := make(map[string]ModuleVersion, len(newDeps))
	for _, dep := range oldDeps {
		before[dep.Path] = dep
	}
	for _, dep := range newDeps {
		after[dep.Path] = dep
	}
	var changes []AboutChangeItem
	for _, path := range aboutUnion(before, after) {
		old, was := before[path]
		next, now := after[path]
		const category = "Dependencies"
		switch {
		case !was:
			changes = append(changes, AboutChangeItem{"added", category, path, aboutModuleVersion(next)})
		case !now:
			changes = append(changes, AboutChangeItem{"removed", category, path, aboutModuleVersion(old)})
		case old != next:
			changes = append(changes, AboutChangeItem{"changed", category, path, aboutWasNow(aboutModuleVersion(old), aboutModuleVersion(next))})
		}
	}
	return changes
}

func aboutModuleVersion(dep ModuleVersion) string {
	if dep.Replaced != "" {
		return dep.Version + " ⇒ " + dep.Replaced
	}
	return dep.Version
}

func (a AboutBinaryInfo) Label() string {
	version, sha := a.Version, a.ShortSHA
	if version == "" {
		version = "unknown"
	}
	if sha == "" {
		sha = "unknown SHA"
	}
	return version + " (" + sha + ")"
}

// FormatChangelogMarkdown projects the same changes shown in the Changes region.
func FormatChangelogMarkdown(diff AboutDiff) string {
	var b strings.Builder
	b.WriteString("## Version Status\n\n")
	status := "installed build unavailable"
	switch {
	case diff.UpToDate && diff.FromLabel != "":
		status = "up to date · showing diff since previous tag " + diff.FromLabel
	case diff.UpToDate:
		status = "up to date"
	case diff.AheadCount > 0:
		status = fmt.Sprintf("+%d commits · press g U to upgrade", diff.AheadCount)
	case diff.Installed.Version != "" && diff.Running.Version == diff.Installed.Version &&
		(diff.Running.Commit == "" || diff.Installed.Commit == ""):
		status = "build revision unavailable"
	case diff.Installed.Version != "":
		status = "different installed build · press g U to upgrade"
	}
	fmt.Fprintf(&b, "%s ⇒ %s · %s\n\n", aboutCode(diff.Running.Label()), aboutCode(diff.Installed.Label()), status)
	for _, row := range []struct {
		label string
		build AboutBinaryInfo
	}{{"Running", diff.Running}, {"Installed", diff.Installed}} {
		if row.build.Version == "" && row.build.BinaryPath == "" {
			continue
		}
		fmt.Fprintf(&b, "- **%s:** %s", row.label, aboutCode(row.build.Label()))
		if row.build.Dirty {
			b.WriteString(" **[dirty]**")
		}
		if row.build.BuiltAt != "" {
			fmt.Fprintf(&b, " · built %s", aboutCode(row.build.BuiltAt))
		}
		if row.build.BinaryPath != "" {
			fmt.Fprintf(&b, " · %s", aboutCode(row.build.BinaryPath))
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\n')

	if diff.FromLabel != "" {
		fmt.Fprintf(&b, "## Deterministic Changes (%s ⇒ %s)\n\n", aboutCode(diff.FromLabel), aboutCode(diff.ToLabel))
		if len(diff.Changes) == 0 {
			b.WriteString("No catalog, dependency, or fix changes in this range.\n\n")
		}
	} else if len(diff.Changes) > 0 {
		b.WriteString("## Build Dependency Changes\n\n")
	}
	groups := map[string][]AboutChangeItem{}
	for _, change := range diff.Changes {
		groups[change.Category] = append(groups[change.Category], change)
	}
	for _, category := range slices.Sorted(maps.Keys(groups)) {
		fmt.Fprintf(&b, "### %s\n\n", category)
		for _, change := range groups[category] {
			fmt.Fprintf(&b, "- %s: %s", change.Change, aboutCode(change.Item))
			if change.Detail != "" {
				fmt.Fprintf(&b, " (%s)", aboutCode(change.Detail))
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	if len(diff.Commits) > 0 {
		total := max(diff.TotalCommits, len(diff.Commits))
		fmt.Fprintf(&b, "### Commits (%d)\n\n", total)
		if total > len(diff.Commits) {
			fmt.Fprintf(&b, "Showing the latest %d commits.\n\n", len(diff.Commits))
		}
		for _, commit := range diff.Commits {
			fmt.Fprintf(&b, "- %s · %s · %s / %s\n", aboutCode(commit.ShortSHA), aboutCode(commit.Subject), aboutCode(commit.Author), commit.Date)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func aboutCode(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	delim := "`"
	for strings.Contains(s, delim) {
		delim += "`"
	}
	if delim != "`" {
		s = " " + s + " "
	}
	return delim + s + delim
}
