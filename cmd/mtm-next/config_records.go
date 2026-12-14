package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func runConfigRecords(args []string, defaultDir string, stdout io.Writer) (bool, error) {
	if len(args) < 2 {
		return false, nil
	}
	kind, action := args[0], args[1]
	switch action {
	case "list", "show", "create", "edit":
	default:
		return false, nil
	}

	name := "mtm-next " + kind + " " + action
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stdout)
	dir := flags.String("config-dir", defaultDir, "directory for config overrides")
	asJSON := flags.Bool("json", false, "emit complete records as JSON")
	fields := values.Map{}
	if action == "create" || action == "edit" {
		flags.Func("title", "record title", func(title string) error {
			fields["title"] = title
			return nil
		})
		flags.Func("fields", "properties as a JSON object", func(raw string) error {
			var properties values.Map
			if err := json.Unmarshal([]byte(raw), &properties); err != nil {
				return err
			}
			if properties == nil {
				return fmt.Errorf("expected a JSON object")
			}
			maps.Copy(fields, properties)
			return nil
		})
		flags.Func("field", "property as name=value (JSON value or literal text, repeatable)", func(assignment string) error {
			key, raw, ok := strings.Cut(assignment, "=")
			if key = strings.TrimSpace(key); key == "" || !ok {
				return fmt.Errorf("expected name=value")
			}
			var value any
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				value = raw
			}
			fields[key] = value
			return nil
		})
	}

	operands := args[2:]
	ref := values.Ref{Kind: kind}
	needsID := action == "show" || action == "edit"
	if needsID && len(operands) > 0 && !strings.HasPrefix(operands[0], "-") {
		ref.ID, operands = operands[0], operands[1:]
	}
	if err := flags.Parse(operands); err != nil {
		return true, ignoreHelp(err)
	}
	if needsID && ref.ID == "" && flags.NArg() == 1 {
		ref.ID = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return true, fmt.Errorf("%s: unexpected argument %q", name, flags.Arg(0))
	}
	if needsID && strings.TrimSpace(ref.ID) == "" {
		return true, fmt.Errorf("%s: record ID required", name)
	}

	cfg, err := config.New(*dir)
	if err != nil {
		return true, err
	}
	if !cfg.Owns(kind) {
		return true, fmt.Errorf("config: no config kind %q", kind)
	}
	return true, runConfigRecordAction(cfg, ref, action, fields, *asJSON, stdout)
}

func runConfigRecordAction(cfg *config.Config, ref values.Ref, action string, fields values.Map, asJSON bool, stdout io.Writer) error {
	switch action {
	case "list":
		set, err := cfg.Query(values.QuerySpec{Kind: ref.Kind, IncludeArchived: true})
		if err != nil {
			return err
		}
		items := set.Items()
		if asJSON {
			rows := make([]values.Map, 0, len(items))
			for _, record := range items {
				rows = append(rows, record.Raw())
			}
			return printJSON(stdout, rows)
		}
		for _, record := range items {
			if _, err := fmt.Fprintf(stdout, "%s\t%s\n", record.Ref().ID, record.Title()); err != nil {
				return err
			}
		}
		return nil
	case "show":
		record, err := cfg.Load(ref)
		if err != nil {
			return err
		}
		raw := record.Raw()
		if asJSON {
			return printJSON(stdout, raw)
		}
		for _, field := range slices.Sorted(maps.Keys(raw)) {
			value, err := json.Marshal(raw[field])
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(stdout, "%s\t%s\n", field, value); err != nil {
				return err
			}
		}
		return nil
	case "create":
		record, err := cfg.Create(ref.Kind, fields)
		if err != nil {
			return err
		}
		return printConfigRecordWrite(stdout, "created", record, asJSON)
	case "edit":
		record, err := cfg.Load(ref)
		if err != nil {
			return err
		}
		saved, err := record.Patch(fields)
		if err != nil {
			return err
		}
		return printConfigRecordWrite(stdout, "edited", saved.Record(), asJSON)
	default:
		return fmt.Errorf("unknown config record command %q", action)
	}
}

func printConfigRecordWrite(stdout io.Writer, action string, record values.Record, asJSON bool) error {
	if asJSON {
		return printJSON(stdout, record.Raw())
	}
	_, err := fmt.Fprintf(stdout, "%s %s\n", action, record.Ref())
	return err
}
