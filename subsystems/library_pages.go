package subsystems

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerLibrarySteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["record.compareVariants"] = p.stepCompareVariants
	steps["record.inspectVariant"] = p.stepInspectVariant
	steps["library.man.index"] = p.stepManIndex
	steps["library.harnesses.index"] = p.stepHarnessIndex
	steps["library.models.index"] = p.stepModelIndex
	steps["library.man.open"] = p.stepManOpen
	steps["library.man.search"] = p.stepManSearch
	steps["library.cli.inspect"] = p.stepCLIInspect
	steps["library.cli.tools"] = p.stepCLITools
	steps["library.colors.tokens"] = p.stepThemeColors
}

// referenceCommand uses the same injectable host runner as Shell I/O.
func (p *Prototype) referenceCommand(ctx context.Context, stdin string, argv ...string) shellio.Result {
	return p.shell.Run(ctx, shellio.Request{Argv: argv, Stdin: stdin, Limit: 2 << 20})
}

func referenceError(result shellio.Result) error {
	switch {
	case result.Error != "":
		return fmt.Errorf("%s", result.Error)
	case result.Truncated:
		return fmt.Errorf("command output exceeded the capture limit")
	case !result.OK():
		detail := strings.TrimSpace(result.Stderr)
		if detail != "" {
			return fmt.Errorf("%s", detail)
		}
		return fmt.Errorf("command exited with status %d", result.ExitCode)
	}
	return nil
}

func (p *Prototype) stepManOpen(rs values.RunState, args values.Args) values.RunState {
	title, text, err := p.readManual(args, 2<<20)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"title": title, "text": text})
}

func (p *Prototype) readManual(args values.Args, limit int) (string, string, error) {
	words := strings.Fields(args.String("topic", ""))
	section := args.String("section", "")
	if len(words) == 2 && section == "" {
		section, words = words[0], words[1:]
	}
	if len(words) != 1 || strings.HasPrefix(words[0], "-") || strings.HasPrefix(section, "-") {
		return "", "", fmt.Errorf("enter a manual topic, optionally preceded by its section")
	}
	topic := words[0]
	argv := []string{"env", "MANPAGER=cat", "PAGER=cat", "MANWIDTH=100", "man"}
	title := topic
	if section != "" {
		title += "(" + section + ")"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if path := args.String("path", ""); filepath.IsAbs(path) {
		argv = append(argv, path)
	} else {
		if section != "" {
			argv = append(argv, section)
		}
		argv = append(argv, topic)
	}
	formatted := p.shell.Run(ctx, shellio.Request{Argv: argv, Limit: limit})
	if err := referenceError(formatted); err != nil && !formatted.Truncated {
		return "", "", fmt.Errorf("man %s: %w", title, err)
	}
	plain := p.shell.Run(ctx, shellio.Request{Argv: []string{"col", "-bx"}, Stdin: formatted.Stdout, Limit: limit})
	if err := referenceError(plain); err != nil && !plain.Truncated {
		return "", "", fmt.Errorf("format man %s: %w", title, err)
	}
	return title, strings.TrimRight(cleanReferenceText(plain.Stdout), "\n"), nil
}

// BSD and GNU apropos emit slightly different spacing and may list aliases.
var manualHeading = regexp.MustCompile(`([^,()\s]+)\s*\(([^()]+)\)`)

func (p *Prototype) stepManSearch(rs values.RunState, args values.Args) values.RunState {
	query := strings.TrimSpace(args.String("query", ""))
	if query == "" || strings.HasPrefix(query, "-") {
		return rs.Fail(fmt.Errorf("enter a manual keyword"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	result := p.referenceCommand(ctx, "", "man", "-k", query)
	rows := parseManualIndex(result.Stdout)
	if result.Error != "" || result.Truncated || (len(rows) == 0 && result.ExitCode > 1) {
		return rs.Fail(referenceError(result))
	}
	title := "Manual matches for " + query
	if len(rows) == 0 {
		title = "No manual matches for " + query
		rows = []values.Map{}
	}
	return rs.WithValue("", values.Map{"title": title, "items": rows})
}

func (p *Prototype) stepCLITools(rs values.RunState, args values.Args) values.RunState {
	set, err := p.reader.Query(values.QuerySpec{Kind: extensions.ToolKind})
	if err != nil {
		return rs.Fail(err)
	}
	rows := []values.Map{}
	names := args.Strings("commands")
	for _, name := range names {
		rows = append(rows, cliToolRow(name, "Inspect command help"))
	}
	for _, tool := range set.Items() {
		name := tool.Field("name").DisplayText()
		if name != "" && strings.HasPrefix(name, "o-") && !slices.Contains(names, name) && tool.Field("binary").DisplayText() != "" {
			rows = append(rows, cliToolRow(name, tool.Field("summary").DisplayText()))
		}
	}
	return rs.WithValue("", rows)
}

func cliToolRow(name, description string) values.Map {
	return values.Map{"id": name, "command": name, "text": name, "title": name, "category": "Command", "description": description}
}

func (p *Prototype) stepCLIInspect(rs values.RunState, args values.Args) values.RunState {
	words := strings.Fields(args.String("command", ""))
	if len(words) == 0 {
		return rs.Fail(fmt.Errorf("enter an executable name and optional subcommands"))
	}
	for _, word := range words {
		if strings.HasPrefix(word, "-") {
			return rs.Fail(fmt.Errorf("enter command names before options"))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := p.referenceCommand(ctx, "", append(slices.Clone(words), "--help")...)
	output := result.Stdout
	if strings.TrimSpace(output) == "" || (!result.OK() && !looksLikeCLIHelp(output)) {
		output = result.Stderr
	}
	rows := cliHelpRows(words, output)
	if result.Error != "" || result.Truncated || (!result.OK() && len(rows) <= 1) {
		return rs.Fail(fmt.Errorf("%s help: %w", words[0], referenceError(result)))
	}
	return rs.WithValue("", values.Map{"title": strings.Join(words, " "), "items": rows})
}

func (p *Prototype) stepThemeColors(rs values.RunState, _ values.Args) values.RunState {
	theme := p.rendering.Resolve(rs.Screen().Theme())
	rows := []values.Map{}
	for _, name := range slices.Sorted(maps.Keys(theme.Roles)) {
		rows = appendThemeColor(rows, name, "Role", theme.Color(name))
	}
	for _, name := range slices.Sorted(maps.Keys(theme.Tones)) {
		tone := theme.Tone(name)
		rows = appendThemeColor(rows, name, "Foreground", tone.Fg)
		rows = appendThemeColor(rows, name, "Background", tone.Bg)
	}
	return rs.WithValue("", values.Map{"items": rows, "theme": theme.Name})
}

func appendThemeColor(rows []values.Map, name, use, color string) []values.Map {
	if color == "" {
		return rows
	}
	hex, rgb, hue := referenceRGB(color)
	text := color
	if hex != "" {
		text = hex
	}
	return append(rows, values.Map{"id": use + ":" + name, "title": name, "use": use,
		"swatch": "██", "hex": hex, "rgb": rgb, "hue": hue, "color": color, "text": text})
}
