package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerLifecycleSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["setting.cycleOption"] = p.stepSettingCycleOption
	steps["binding.reload"] = p.stepBindingReload
	steps["app.upgrade"] = p.stepAppUpgrade
}

// stepSettingCycleOption uses the setting record's declared options and reloads the active page.
func (p *Prototype) stepSettingCycleOption(rs values.RunState, args values.Args) values.RunState {
	ref := values.Ref{Kind: "setting", ID: args.String("key", "")}
	rec, err := p.config.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	for _, cap := range rec.Capabilities() {
		if cap.Name == "record.prop.cycle" {
			rs = cap.Apply(rs, values.Args{"field": "value"})
			if rs.Err() != nil {
				return rs
			}
			screen, err := rs.Screen().RefreshTop()
			return rs.WithScreen(screen).Fail(err)
		}
	}
	return rs.Fail(fmt.Errorf("setting %s has no cycle capability", ref.ID))
}

func (p *Prototype) stepBindingReload(rs values.RunState, _ values.Args) values.RunState {
	if p.config == nil {
		return rs.Fail(fmt.Errorf("binding.reload: config subsystem unavailable"))
	}
	if err := p.config.Reload(); err != nil {
		return rs.Fail(fmt.Errorf("binding.reload: %w", err))
	}
	screen := rs.Screen()
	if refreshed, err := screen.RefreshTop(); err == nil {
		screen = refreshed
	}
	return rs.WithScreen(screen.Notify(values.Toast{
		Message: "Bindings and config reloaded",
		Tone:    "success",
	})).WithValue("", true)
}

func (p *Prototype) stepAppUpgrade(rs values.RunState, args values.Args) values.RunState {
	target := strings.TrimSpace(args.String("binary", ""))
	if target == "" && p.config != nil {
		target = strings.TrimSpace(p.config.Settings().String("app.upgradeTarget", "auto"))
	}
	if target == "" {
		target = "auto"
	}
	payload := values.Map{
		"binary":     target,
		"skipDaemon": args.Bool("skipDaemon", false),
	}
	return rs.WithEffect(values.Effect{
		Kind:    values.EffectUpgrade,
		Payload: payload,
	}).WithValue("", payload)
}
