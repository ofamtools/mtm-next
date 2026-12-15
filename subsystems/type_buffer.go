package subsystems

import "ofam.dev/mtm-next/subsystems/values"

// replayKey uses the same evaluator, executor, chord fallback, and frame trace
// as live keyboard input. BindingReplay prevents picker search from collecting
// the replayed event again.
func (t *TurnCoordinator) replayKey(key values.KeyEvent) {
	for {
		eval := t.proto.Actions().Evaluate(key, t.screen)
		t.frame.evaluated(key, t.screen, eval)
		t.screen = eval.Screen()
		if fx, ok := eval.TimeoutEffect(); ok {
			t.effects = append(t.effects, fx)
		}
		if !t.applyInput(eval, key) {
			return
		}
	}
}

func (t *TurnCoordinator) autoReplayTypeBuffer(ev values.InputEvent, before values.Region) {
	key, ok := ev.(values.KeyEvent)
	if !ok || key.BindingReplay {
		return
	}
	page, region := t.screen.Top().Page().FocusedLeaf()
	settings := page.Settings()
	if settings == nil || !settings.Bool("list.typeBuffer.autoReplayBindings", false) {
		return
	}
	keys := region.TypeBufferKeys()
	if region.ID() != before.ID() || len(keys) < 2 || len(keys) <= len(before.TypeBufferKeys()) {
		return
	}
	repeated := true
	for _, candidate := range keys[1:] {
		if candidate.Key != keys[0].Key || candidate.Text != keys[0].Text {
			repeated = false
			break
		}
	}
	if !repeated && !t.typeBufferMatches(keys, region.ID()) {
		return
	}
	command := values.CommandEvent{Command: values.Command{Verb: "list.bufferReplay", Owner: region.Ref()}}
	eval := t.proto.Actions().Evaluate(command, t.screen)
	t.frame.evaluated(command, t.screen, eval)
	run := t.proto.Actions().Execute(eval)
	t.frame.ran(run)
	t.applyRun(run)
}

// typeBufferMatches probes full sequences without executing them. A pending
// chord or an unmatched tail keeps the user's text available for filtering.
func (t *TurnCoordinator) typeBufferMatches(keys []values.KeyEvent, regionID string) bool {
	screen := t.screen.UpdateRegion(regionID, func(r values.Region) values.Region { return r.ClearTypeBuffer() })
	screen = screen.WithChord(screen.Chord().Clear())
	for _, key := range keys {
		key.BindingReplay = true
		for {
			eval := t.proto.Actions().Evaluate(key, screen)
			screen = eval.Screen()
			if eval.Outcome() != values.OutcomePending && !eval.Ready() {
				return false
			}
			if !eval.NeedsReplay() {
				break
			}
		}
	}
	return screen.Chord().Idle()
}
