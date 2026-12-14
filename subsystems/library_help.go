package subsystems

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

var (
	helpColumns    = regexp.MustCompile(`\t+| {2,}`)
	helpPositional = regexp.MustCompile(`<[^<>]+>|\[[^\[\]]+\]|(?:^|\s)([A-Z][A-Z0-9_-]+)(?:\s|$)`)
	helpANSI       = regexp.MustCompile("\\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\\x07\\x1b]*(?:\\x07|\\x1b\\\\)|.)")
)

func cleanReferenceText(text string) string {
	text = helpANSI.ReplaceAllString(text, "")
	return strings.Map(func(r rune) rune {
		if (r < 32 && r != '\n' && r != '\t') || (r >= 127 && r <= 159) {
			return -1
		}
		return r
	}, text)
}

// Some tools write help to stderr or exit nonzero after printing it.
func looksLikeCLIHelp(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "usage") || strings.Contains(lower, "commands") || strings.Contains(lower, "options:") || json.Valid([]byte(output))
}

type helpDocument struct {
	Name, Command, Title            string
	Description, Summary, Usage     string
	Commands, Subcommands           []json.RawMessage
	Flags, Options, Args, Arguments []json.RawMessage
}

func cliHelpRows(argv []string, raw string) []values.Map {
	path := strings.Join(argv, " ")
	output := strings.TrimSpace(cleanReferenceText(raw))
	root := values.Map{"id": "command", "title": path, "text": path, "category": "Command", "description": "Usage and help"}
	if output != "" {
		root["help"] = output
	}
	rows := []values.Map{root}
	var doc helpDocument
	if strings.HasPrefix(output, "{") && json.Unmarshal([]byte(output), &doc) == nil {
		return appendJSONHelp(rows, path, doc)
	}
	return appendTextHelp(rows, path, output)
}

func appendJSONHelp(rows []values.Map, path string, doc helpDocument) []values.Map {
	groups := []struct {
		label string
		items []json.RawMessage
	}{
		{"Subcommand", append(doc.Commands, doc.Subcommands...)},
		{"Option", append(doc.Flags, doc.Options...)},
		{"Argument", append(doc.Args, doc.Arguments...)},
	}
	for _, group := range groups {
		for _, raw := range group.items {
			var child helpDocument
			if json.Unmarshal(raw, &child) != nil {
				_ = json.Unmarshal(raw, &child.Name)
			}
			name := firstHelpText(child.Name, child.Command, child.Title)
			if name == "" {
				continue
			}
			description := firstHelpText(child.Description, child.Summary)
			rows = appendHelpRow(rows, path, group.label, name, description)
			if group.label == "Subcommand" {
				rows = appendJSONHelp(rows, path+" "+name, child)
			}
		}
	}
	return appendUsageArgs(rows, path, doc.Usage)
}

func firstHelpText(choices ...string) string {
	for _, choice := range choices {
		if choice != "" {
			return choice
		}
	}
	return ""
}

func appendTextHelp(rows []values.Map, path, output string) []values.Map {
	var category string
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		switch {
		case trimmed == "":
			continue
		case strings.HasPrefix(lower, "usage"):
			_, usage, _ := strings.Cut(trimmed, ":")
			rows = appendUsageArgs(rows, path, usage)
			category = ""
		case strings.HasSuffix(trimmed, ":"):
			category = ""
			switch {
			case strings.Contains(lower, "commands"):
				category = "Subcommand"
			case strings.Contains(lower, "argument"), strings.Contains(lower, "operand"):
				category = "Argument"
			case strings.Contains(lower, "option"), strings.Contains(lower, "flag"):
				category = "Option"
			}
		case strings.HasPrefix(trimmed, "-"):
			name, description := helpRowParts(trimmed)
			rows = appendHelpRow(rows, path, "Option", name, description)
		case len(line) != len(trimmed) && category != "":
			name, description := helpRowParts(trimmed)
			if len(helpColumns.Split(trimmed, -1)) > 1 || category == "Argument" {
				rows = appendHelpRow(rows, path, category, name, description)
			} else if last := rows[len(rows)-1]; last["category"] == "Option" {
				last["description"] = strings.TrimSpace(fmt.Sprint(last["description"]) + " " + trimmed)
			}
		case strings.HasPrefix(line, "\t"):
			if last := rows[len(rows)-1]; last["category"] == "Option" {
				last["description"] = strings.TrimSpace(fmt.Sprint(last["description"]) + " " + trimmed)
			}
		}
	}
	return rows
}

func helpRowParts(line string) (name, description string) {
	parts := helpColumns.Split(line, -1)
	name = parts[0]
	for _, part := range parts[1:] {
		if part == "(inline)" || part == "(external)" {
			continue
		}
		description = part
		break
	}
	return name, description
}

func appendUsageArgs(rows []values.Map, path, usage string) []values.Map {
	for _, match := range helpPositional.FindAllString(usage, -1) {
		name := strings.TrimSpace(match)
		key := strings.Trim(strings.ToLower(name), "[]<>")
		switch key {
		case "flag", "flags", "option", "options", "command", "subcommand":
			continue
		}
		if strings.Contains(key, "|") && strings.HasPrefix(name, "<") {
			for _, command := range strings.Split(strings.Trim(name, "<>"), "|") {
				if strings.HasPrefix(command, "-") {
					continue
				}
				rows = appendHelpRow(rows, path, "Subcommand", command, "From command usage")
			}
		} else if !strings.HasPrefix(key, "-") {
			rows = appendHelpRow(rows, path, "Argument", name, "From command usage")
		}
	}
	return rows
}

func appendHelpRow(rows []values.Map, path, category, name, description string) []values.Map {
	if name == "" {
		return rows
	}
	row := values.Map{"title": name, "category": category, "description": description, "help": description}
	part := name
	if category == "Subcommand" {
		if words := strings.Fields(strings.SplitN(name, ",", 2)[0]); len(words) > 0 {
			part = words[0]
			row["command"] = path + " " + part
		}
	}
	if category == "Option" {
		if _, alias, ok := strings.Cut(part, ","); ok && strings.HasPrefix(strings.TrimSpace(alias), "--") {
			part = strings.TrimSpace(alias)
		}
	}
	row["text"] = path + " " + part
	row["path"] = path
	row["id"] = category + ":" + row["text"].(string)
	for _, existing := range rows {
		if existing["id"] == row["id"] {
			return rows
		}
	}
	return append(rows, row)
}

func referenceRGB(color string) (hex, rgb, hue string) {
	color, ok := strings.CutPrefix(color, "#")
	if !ok {
		return "", "", ""
	}
	if len(color) == 3 {
		color = fmt.Sprintf("%c%c%c%c%c%c", color[0], color[0], color[1], color[1], color[2], color[2])
	}
	code, err := strconv.ParseUint(color, 16, 24)
	if err != nil || len(color) != 6 {
		return "", "", ""
	}
	r, g, b := int(code>>16), int(code>>8&255), int(code&255)
	high, low := max(r, g, b), min(r, g, b)
	hue = "Neutral"
	if 10*(high-low) >= high && high != low {
		var degrees int
		switch high {
		case r:
			degrees = 60 * (g - b) / (high - low)
		case g:
			degrees = 120 + 60*(b-r)/(high-low)
		case b:
			degrees = 240 + 60*(r-g)/(high-low)
		}
		hue = [...]string{"Red", "Orange", "Yellow", "Green", "Green", "Cyan", "Cyan", "Blue", "Blue", "Purple", "Magenta", "Pink"}[(degrees+375)%360/30]
	}
	return fmt.Sprintf("#%06X", code), fmt.Sprintf("%d, %d, %d", r, g, b), hue
}
