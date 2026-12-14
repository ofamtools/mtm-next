package subsystems

import (
	"slices"
	"time"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

// WithPageUsageClock supplies the clock used to record route transitions.
func WithPageUsageClock(now func() time.Time) PrototypeOption {
	return func(opts *prototypeOptions) {
		if now != nil {
			opts.pageUsageClock = now
		}
	}
}

func (t *TurnCoordinator) trackPageUsage() {
	exiting := slices.ContainsFunc(t.effects, func(effect values.Effect) bool {
		return effect.Kind == "quit"
	})
	screen, accessed, exited := t.screen.PageUsageTransition(exiting)
	if len(accessed)+len(exited) == 0 {
		return
	}
	at := t.proto.pageUsageClock()
	updates := make([]records.BookkeepingInput, 0, len(accessed)+len(exited))
	for _, visit := range exited {
		updates = append(updates, pageUsageUpdate(visit, at, values.PageUsage.Exit))
	}
	for _, visit := range accessed {
		updates = append(updates, pageUsageUpdate(visit, at, values.PageUsage.Access))
	}
	if err := t.proto.records.RecordBookkeeping(at, updates); err != nil {
		t.screen = t.screen.Notify(values.Toast{Message: err.Error(), Tone: "error"})
		return
	}
	t.screen = screen
}

func pageUsageUpdate(visit values.PageVisit, at time.Time, observe func(values.PageUsage, time.Time) values.PageUsage) records.BookkeepingInput {
	return records.BookkeepingInput{
		Ref:     visit.Ref(),
		Initial: values.Map{"title": visit.Key, "routeKey": visit.Key, "view": visit.View},
		Update: func(fields values.Map) values.Map {
			return observe(values.PageUsageFromProperties(fields), at).Properties()
		},
	}
}
