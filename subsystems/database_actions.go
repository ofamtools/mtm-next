package subsystems

import (
	"fmt"
	"path/filepath"
	"slices"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	EffectDatabaseSwitch  = "db.switch"
	EffectDatabaseCutover = "db.cutover"
)

// OpenDatabaseStartupPrompt mounts the standard picker with the choices from
// the configured startup page when the user has enabled the prompt.
func (p *Prototype) OpenDatabaseStartupPrompt(screen values.Screen, source, target string, diverged bool) (values.Screen, error) {
	if !p.settings.Bool("db.startupPrompt", true) {
		return screen, nil
	}
	verb := "db.openStartupChoices"
	if diverged {
		verb = "db.openDivergedStartupChoices"
	}
	event := values.CommandEvent{Command: values.Command{Verb: verb, Args: values.Args{"source": source, "target": target}}}
	state := p.actions.Execute(p.actions.Evaluate(event, screen)).State()
	return state.Screen(), state.Err()
}

func (p *Prototype) stepDatabaseInspect(rs values.RunState, args values.Args) values.RunState {
	path := args.String("path", "")
	if path == "" {
		return rs.Fail(fmt.Errorf("db.inspect: a database path is required"))
	}
	db, err := records.InspectDatabase(path)
	return withActionResult(rs, db, err)
}

func (p *Prototype) stepDatabaseSwitch(rs values.RunState, args values.Args) values.RunState {
	path := args.String("path", "")
	if path == "" {
		return rs.Fail(fmt.Errorf("db.switch: a database path is required"))
	}
	return rs.WithEffect(values.Effect{Kind: EffectDatabaseSwitch, Payload: values.Map{
		"path": path, "persist": args.Bool("persist", false), "route": args.String("route", ""),
	}})
}

func (p *Prototype) stepDatabaseSync(rs values.RunState, args values.Args) values.RunState {
	dryRun := args.Bool("dryRun", false)
	report, err := records.SyncDatabases(args.String("source", ""), args.String("target", ""), records.SyncOptions{
		DryRun: dryRun, Backup: p.settings.Bool("db.backupBeforeSync", true),
	})
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", report)
	if dryRun || rs.Screen().Top().Page().Route().View == "" {
		return rs
	}
	screen, err := rs.Screen().ReloadTop()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.Notify(values.Toast{Message: databaseSyncCounts(report), Tone: "success"}))
}

func (p *Prototype) stepDatabaseCutover(rs values.RunState, args values.Args) values.RunState {
	if args.Bool("dryRun", false) {
		return p.stepDatabaseSync(rs, args)
	}
	source, target := args.String("source", ""), args.String("target", "")
	if rs.Screen().Top().Page().Route().View == "" {
		report, err := records.SyncDatabases(source, target, records.SyncOptions{
			Cutover: true, Backup: p.settings.Bool("db.backupBeforeSync", true),
		})
		return withActionResult(rs, report, err)
	}
	return rs.WithEffect(values.Effect{Kind: EffectDatabaseCutover, Payload: values.Map{
		"source": source, "target": target,
	}})
}

func (p *Prototype) stepDatabaseSyncSummary(rs values.RunState, args values.Args) values.RunState {
	report, ok := args["report"].(records.SyncReport)
	if !ok {
		return rs.Fail(fmt.Errorf("db.syncSummary: a synchronization report is required"))
	}
	summary := fmt.Sprintf("Source %s\n\nDestination %s\n\n%s\n\n%s",
		report.Source, report.Target, databaseSyncCounts(report), args.String("note", ""))
	return rs.WithValue("", summary)
}

func databaseSyncCounts(report records.SyncReport) string {
	return fmt.Sprintf("Inserted %d · updated %d · kept %d · relations merged %d · turns preserved %d",
		report.Inserted, report.Updated, report.Kept, report.RelationsMerged, report.TurnsPreserved)
}

func (p *Prototype) stepOtherDatabases(rs values.RunState, args values.Args) values.RunState {
	source := args.String("path", "")
	spec := values.QuerySpec{Kind: databaseKind, SortBy: "name"}
	if args.Bool("existingOnly", false) {
		spec.Where = values.Map{"exists": true}
	}
	set, err := p.reader.Query(spec)
	if err != nil {
		return rs.Fail(err)
	}
	items := slices.DeleteFunc(set.Items(), func(rec values.Record) bool {
		return rec.Field("path").DisplayText() == source
	})
	return rs.WithValue("", values.NewRecordSet(items, p.reader))
}

func (p *Prototype) stepDatabaseCheckPair(rs values.RunState, args values.Args) values.RunState {
	source, target := args.String("source", ""), args.String("target", "")
	if source == "" || target == "" || filepath.Clean(source) == filepath.Clean(target) {
		return rs.Fail(fmt.Errorf("choose two distinct database paths"))
	}
	return rs
}
