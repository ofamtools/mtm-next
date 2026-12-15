package subsystems

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

type manualIndex struct {
	mu   sync.Mutex
	rows []values.Map
}

var manualDirectory = regexp.MustCompile(`^(?:man|cat)[a-zA-Z0-9]+$`)
var manualSuffix = regexp.MustCompile(`^[0-9][a-zA-Z0-9]*$|^[nl]$`)

func (p *Prototype) stepManIndex(rs values.RunState, args values.Args) values.RunState {
	p.manuals.mu.Lock()
	defer p.manuals.mu.Unlock()
	if p.manuals.rows == nil || args.Bool("refresh", false) {
		p.manuals.rows = p.discoverManuals()
	}
	return rs.WithValue("", p.manuals.rows)
}

func (p *Prototype) discoverManuals() []values.Map {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	paths := p.shell.Run(ctx, shellio.Request{Argv: []string{"manpath"}, Limit: 1 << 20})
	roots := filepath.SplitList(strings.TrimSpace(paths.Stdout))
	environment := filepath.SplitList(os.Getenv("MANPATH"))
	roots = append(roots, environment...)
	if len(roots) == 0 || slices.Contains(environment, "") {
		roots = append(roots, "/usr/share/man", "/opt/homebrew/share/man", "/usr/local/share/man")
	}
	descriptions := map[string]string{}
	apropos := p.shell.Run(ctx, shellio.Request{Argv: []string{"man", "-k", "."}, Limit: 16 << 20})
	index := parseManualIndex(apropos.Stdout)
	for _, row := range index {
		descriptions[values.Args(row).String("title", "")] = values.Args(row).String("description", "")
	}
	seenRoots, seenPaths, found := map[string]bool{}, map[string]bool{}, map[string]bool{}
	rows := []values.Map{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if seenRoots[root] {
			continue
		}
		seenRoots[root] = true
		rows = append(rows, scanManualRoot(root, descriptions, seenPaths, found)...)
	}
	for _, row := range index {
		if !found[values.Args(row).String("title", "")] {
			rows = append(rows, row)
		}
	}
	slices.SortStableFunc(rows, func(a, b values.Map) int {
		return strings.Compare(strings.ToLower(values.Args(a).String("topic", "")), strings.ToLower(values.Args(b).String("topic", "")))
	})
	return rows
}

func parseManualIndex(output string) []values.Map {
	rows := []values.Map{}
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		head, description, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		for _, match := range manualHeading.FindAllStringSubmatch(head, -1) {
			topic, section := match[1], strings.TrimSpace(match[2])
			title := topic + "(" + section + ")"
			if !seen[title] {
				seen[title] = true
				rows = append(rows, manualRow(topic, section, "", strings.TrimSpace(description)))
			}
		}
	}
	return rows
}

func scanManualRoot(root string, descriptions map[string]string, seenPaths, found map[string]bool) []values.Map {
	var rows []values.Map
	// Resolve the root for traversal when the manpath itself is a symlink,
	// while retaining the configured path as the installation location.
	walkRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	_ = filepath.WalkDir(walkRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !manualDirectory.MatchString(filepath.Base(filepath.Dir(path))) {
			return nil
		}
		topic, section, ok := manualFilename(entry.Name())
		if !ok {
			return nil
		}
		relative, err := filepath.Rel(walkRoot, path)
		if err != nil {
			return nil
		}
		location := filepath.Join(root, relative)
		title := topic + "(" + section + ")"
		key := title + "\x00" + location
		if !seenPaths[key] {
			rows = append(rows, manualRow(topic, section, location, descriptions[title]))
			found[title], seenPaths[key] = true, true
		}
		return nil
	})
	return rows
}

func manualFilename(name string) (topic, section string, ok bool) {
	for _, compression := range []string{".gz", ".bz2", ".xz", ".zst", ".lzma", ".Z"} {
		name = strings.TrimSuffix(name, compression)
	}
	ext := filepath.Ext(name)
	section = strings.TrimPrefix(ext, ".")
	topic = strings.TrimSuffix(name, ext)
	return topic, section, topic != "" && manualSuffix.MatchString(section)
}

func manualRow(topic, section, path, description string) values.Map {
	title := fmt.Sprintf("%s(%s)", topic, section)
	source, id := "man", title
	switch {
	case strings.HasPrefix(path, "/usr/share/"):
		source = "system"
	case strings.HasPrefix(path, "/opt/homebrew/") || strings.Contains(path, "/Cellar/"):
		source = "homebrew"
	case path != "":
		source = "local"
	}
	if path != "" {
		id = title + "/" + path
	}
	return values.Map{"id": id, "title": title, "topic": topic, "section": section, "path": path,
		"source": source, "description": description, "text": "man " + section + " " + topic}
}
