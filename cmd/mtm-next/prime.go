package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"ofam.dev/mtm-next/setup"
	"ofam.dev/mtm-next/subsystems/catalog"
)

func runPrime(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("mtm-next prime", flag.ContinueOnError)
	fs.SetOutput(stdout)
	asJSON := fs.Bool("json", false, "emit JSON output")
	mode := fs.String("mode", "auto", "guidance mode: auto, mcp, or cli")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	m := strings.ToLower(strings.TrimSpace(*mode))
	if m != "auto" && m != "mcp" && m != "cli" {
		return fmt.Errorf("unknown --mode %q (want auto, mcp, or cli)", *mode)
	}
	rawVerbs := catalog.New().Open().AllVerbs()
	tools := make([]setup.ToolSummary, 0, len(rawVerbs))
	for _, v := range rawVerbs {
		group := v.NounKind
		if group == "" {
			group, _, _ = strings.Cut(v.ID, ".")
		}
		tools = append(tools, setup.ToolSummary{Name: v.ID, Group: group, Description: v.Description})
	}
	rep := setup.Prime(setup.PrimeInput{
		Mode:    m,
		Version: Version,
		Env: map[string]string{
			"MTM_PANE_ID": os.Getenv("MTM_PANE_ID"),
			"MTM_TASK_ID": os.Getenv("MTM_TASK_ID"),
			"MTM_MCP_URL": os.Getenv("MTM_MCP_URL"),
			"MTM_SOCKET":  os.Getenv("MTM_SOCKET"),
		},
		Tools: tools,
	})
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	_, err := io.WriteString(stdout, setup.FormatPrime(rep))
	return err
}

func runSkill(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("mtm-next skill", flag.ContinueOnError)
	fs.SetOutput(stdout)
	list := fs.Bool("list", false, "list available embedded skills")
	all := fs.Bool("all", false, "print every embedded skill")
	asJSON := fs.Bool("json", false, "emit JSON output (with --list)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	rest := fs.Args()
	if *all || (len(rest) == 1 && rest[0] == "all") {
		skills, err := setup.ListSkills()
		if err != nil {
			return err
		}
		for i, s := range skills {
			text, err := setup.ReadSkill(s.Name)
			if err != nil {
				return err
			}
			if i > 0 {
				_, _ = io.WriteString(stdout, "\n---\n\n")
			}
			if _, err := io.WriteString(stdout, text); err != nil {
				return err
			}
		}
		return nil
	}
	if *list || len(rest) == 0 {
		skills, err := setup.ListSkills()
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(skills)
		}
		for _, s := range skills {
			desc, _, _ := strings.Cut(strings.TrimSpace(s.Description), ". ")
			if _, err := fmt.Fprintf(stdout, "%-22s %s\n", s.Name, desc); err != nil {
				return err
			}
		}
		return nil
	}
	text, err := setup.ReadSkill(rest[0])
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, text)
	return err
}

// parseTopLevelSkillFlag recognizes `mtm-next --skill [topic]` and `-skill[=topic]`
// before flag.Parse so optional positional topics work identically to `tuios --skill`.
func parseTopLevelSkillFlag(args []string) (skillArgs []string, ok bool) {
	if len(args) == 0 {
		return nil, false
	}
	a := args[0]
	switch {
	case a == "--skill" || a == "-skill":
		return args[1:], true
	case strings.HasPrefix(a, "--skill="):
		return append([]string{strings.TrimPrefix(a, "--skill=")}, args[1:]...), true
	case strings.HasPrefix(a, "-skill="):
		return append([]string{strings.TrimPrefix(a, "-skill=")}, args[1:]...), true
	default:
		return nil, false
	}
}
