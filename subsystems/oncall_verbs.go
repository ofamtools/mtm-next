package subsystems

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

// oncallScheduleID is the schedule record on-call polling runs on. It is an
// ordinary schedule: it shows, edits and pauses like any other.
const oncallScheduleID = "oncall-poll"

// oncallSourceTimeout bounds one signal source command.
const oncallSourceTimeout = 2 * time.Minute

func (p *Prototype) registerOncallVerbs(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["oncall.status"] = p.stepOncallStatus
	steps["oncall.toggle"] = p.stepOncallToggle
	steps["oncall.ensureSchedule"] = p.stepOncallEnsureSchedule
	steps["oncall.poll"] = p.stepOncallPoll
}

// oncallConfig is the on-call settings read at one moment.
type oncallConfig struct {
	mode         string
	start        string
	weeks        int
	pollInterval string
	pollCommand  string
	sources      []oncallSource
	github       string
}

type oncallSource struct {
	Command string `json:"command"`
	Source  string `json:"source,omitempty"`
}

func (p *Prototype) oncallSetting(key string) any {
	rec, err := p.Config().Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		return nil
	}
	return rec.Raw()["value"]
}

func (p *Prototype) oncallConfig() oncallConfig {
	text := func(key, fallback string) string {
		return values.Args{"v": p.oncallSetting(key)}.String("v", fallback)
	}
	cfg := oncallConfig{
		mode:         strings.ToLower(strings.TrimSpace(text("oncall.mode", "off"))),
		start:        strings.TrimSpace(text("oncall.start", "")),
		weeks:        values.Args{"v": p.oncallSetting("oncall.weeks")}.Int("v", 1),
		pollInterval: text("oncall.pollInterval", "10m"),
		pollCommand:  text("oncall.pollCommand", "mtm-next mcp call oncall.poll '{}'"),
		github:       text("github.username", ""),
	}
	cfg.sources = oncallSources(p.oncallSetting("oncall.sources"))
	return cfg
}

// oncallSources reads a list of commands or {command, source} objects. A
// command's default source is its program name without the o- prefix.
func oncallSources(v any) []oncallSource {
	var list []any
	switch x := v.(type) {
	case []any:
		list = x
	case []string:
		for _, s := range x {
			list = append(list, s)
		}
	case string:
		for _, s := range strings.Split(x, ",") {
			list = append(list, s)
		}
	}
	var out []oncallSource
	for _, item := range list {
		var src oncallSource
		switch x := item.(type) {
		case string:
			src.Command = x
		case map[string]any:
			src.Command, _ = x["command"].(string)
			src.Source, _ = x["source"].(string)
		}
		src.Command = strings.TrimSpace(src.Command)
		if src.Command == "" {
			continue
		}
		if src.Source == "" {
			program, _, _ := strings.Cut(src.Command, " ")
			src.Source = strings.TrimPrefix(program[strings.LastIndex(program, "/")+1:], "o-")
		}
		out = append(out, src)
	}
	return out
}

// active reports whether on-call is on at now: always for on, never for
// off, and within start plus weeks for auto.
func (c oncallConfig) active(now time.Time) (bool, string) {
	switch c.mode {
	case "on":
		return true, ""
	case "auto":
		start, err := time.ParseInLocation("2006-01-02", c.start, now.Location())
		if err != nil {
			return false, ""
		}
		end := start.AddDate(0, 0, 7*max(c.weeks, 1))
		return !now.Before(start) && now.Before(end), end.Format("2006-01-02")
	default:
		return false, ""
	}
}

// oncallCron turns a poll interval such as 10m or 2h into a cron spec.
func oncallCron(interval string) (string, error) {
	d, err := time.ParseDuration(strings.TrimSpace(interval))
	if err != nil {
		return "", fmt.Errorf("oncall.pollInterval %q is not a duration (10m, 1h)", interval)
	}
	switch {
	case d >= time.Hour && d%time.Hour == 0 && d < 24*time.Hour:
		return fmt.Sprintf("0 */%d * * *", int(d/time.Hour)), nil
	case d >= time.Minute && d%time.Minute == 0 && d < time.Hour:
		return fmt.Sprintf("*/%d * * * *", int(d/time.Minute)), nil
	default:
		return "", fmt.Errorf("oncall.pollInterval %q must be whole minutes under an hour or whole hours under a day", interval)
	}
}

func (p *Prototype) oncallStatus(cfg oncallConfig) values.Map {
	active, endsOn := cfg.active(time.Now())
	sources := make([]values.Map, 0, len(cfg.sources))
	for _, src := range cfg.sources {
		sources = append(sources, values.Map{"command": src.Command, "source": src.Source})
	}
	out := values.Map{
		"mode": cfg.mode, "active": active, "start": cfg.start, "weeks": cfg.weeks,
		"pollInterval": cfg.pollInterval, "pollCommand": cfg.pollCommand,
		"sources": sources, "githubUsername": cfg.github,
	}
	if endsOn != "" {
		out["endsOn"] = endsOn
	}
	if rec, err := p.store.Get(data.Record{Kind: data.KindSchedule, ID: oncallScheduleID}.Ref()); err == nil {
		out["schedule"] = values.Map{
			"ref": rec.Ref(), "paused": rec.Bool("paused"), "cron": rec.Text("cron"), "command": rec.Text("command"),
		}
	}
	return out
}

func (p *Prototype) stepOncallStatus(rs values.RunState, _ values.Args) values.RunState {
	return rs.WithValue("", p.oncallStatus(p.oncallConfig()))
}

// stepOncallToggle sets oncall.mode (on, off or auto; without a mode it
// flips between on and off) and brings the poll schedule in line.
func (p *Prototype) stepOncallToggle(rs values.RunState, args values.Args) values.RunState {
	cfg := p.oncallConfig()
	mode := strings.ToLower(strings.TrimSpace(args.String("mode", "")))
	if mode == "" {
		if active, _ := cfg.active(time.Now()); active {
			mode = "off"
		} else {
			mode = "on"
		}
	}
	if mode != "on" && mode != "off" && mode != "auto" {
		return rs.Fail(fmt.Errorf("oncall.toggle mode %q: use on, off or auto", mode))
	}
	rec, err := p.Config().Load(values.Ref{Kind: "setting", ID: "oncall.mode"})
	if err != nil {
		return rs.Fail(err)
	}
	if _, err := rec.Set("value", mode); err != nil {
		return rs.Fail(err)
	}
	cfg.mode = mode
	if err := p.ensureOncallSchedule(cfg, ownerOrAgent(rs, args)); err != nil {
		return rs.Fail(err)
	}
	return p.finishSlackStep(rs, p.oncallStatus(cfg))
}

func (p *Prototype) stepOncallEnsureSchedule(rs values.RunState, args values.Args) values.RunState {
	cfg := p.oncallConfig()
	if err := p.ensureOncallSchedule(cfg, ownerOrAgent(rs, args)); err != nil {
		return rs.Fail(err)
	}
	return p.finishSlackStep(rs, p.oncallStatus(cfg))
}

// ensureOncallSchedule creates or updates the poll schedule: a run schedule
// whose command polls every source, paused while on-call is not active.
func (p *Prototype) ensureOncallSchedule(cfg oncallConfig, agent string) error {
	actor := records.DefaultActor
	if id := strings.TrimSpace(agent); id != "" {
		actor.Kind, actor.ID, actor.Label = "agent", id, "mtm"
	}
	cron, err := oncallCron(cfg.pollInterval)
	if err != nil {
		return err
	}
	active, _ := cfg.active(time.Now())
	fields := map[string]any{
		"title":        "On-call signal poll",
		"scheduleKind": "run",
		"cron":         cron,
		"command":      cfg.pollCommand,
		"paused":       !active,
	}
	ref := data.Record{Kind: data.KindSchedule, ID: oncallScheduleID}.Ref()
	existing, err := p.store.Get(ref)
	switch {
	case errors.Is(err, data.ErrNotFound):
		if !active {
			return nil
		}
		_, _, err = p.store.Create(data.CreateInput{Kind: data.KindSchedule, ID: oncallScheduleID, Fields: fields}, actor)
		return err
	case err != nil:
		return err
	}
	changed := map[string]any{}
	for k, v := range fields {
		if cur, _ := existing.Value(k); fmt.Sprint(cur) != fmt.Sprint(v) {
			changed[k] = v
		}
	}
	if len(changed) == 0 {
		return nil
	}
	_, _, err = p.store.Patch(data.PatchInput{Ref: ref, Fields: changed, Summary: "oncall: sync poll schedule"}, actor)
	return err
}

// stepOncallPoll runs every signal source command and ingests what each
// prints through signal.ingest. A failed source is reported and the rest
// still run. sources overrides oncall.sources for one poll.
func (p *Prototype) stepOncallPoll(rs values.RunState, args values.Args) values.RunState {
	cfg := p.oncallConfig()
	if override, ok := args["sources"]; ok && override != nil {
		cfg.sources = oncallSources(override)
	}
	actor := callActorID(rs, args)
	results := make([]values.Map, 0, len(cfg.sources))
	ingested, duplicates := 0, 0
	for _, src := range cfg.sources {
		result := values.Map{"command": src.Command, "source": src.Source}
		results = append(results, result)
		ctx, cancel := context.WithTimeout(context.Background(), oncallSourceTimeout)
		run := p.shell.Run(ctx, shellio.Request{Command: src.Command, Timeout: oncallSourceTimeout})
		cancel()
		if !run.OK() {
			result["error"] = strings.TrimSpace(run.Error + " " + run.Stderr)
			result["exitCode"] = run.ExitCode
			continue
		}
		signals, err := parseSignalJSON([]byte(run.Stdout))
		if err != nil {
			result["error"] = fmt.Sprintf("decode signals: %v", err)
			continue
		}
		out, err := p.ingestSignals(signals, src.Source, actor)
		if err != nil {
			result["error"] = err.Error()
			continue
		}
		for k, v := range out {
			result[k] = v
		}
		ingested += out["ingested"].(int)
		duplicates += out["duplicates"].(int)
	}
	return p.finishSlackStep(rs, values.Map{"sources": results, "ingested": ingested, "duplicates": duplicates})
}
