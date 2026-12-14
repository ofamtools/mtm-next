package subsystems

import "ofam.dev/mtm-next/subsystems/values"

func (t *TurnCoordinator) recordJump() {
	if t.jumpBefore == nil {
		return
	}
	before := *t.jumpBefore
	t.screen = t.screen.RecordJumpFrom(before)
	prior, current := before.Top().Page(), t.screen.Top().Page()
	if t.screen.Top().Z() != 0 || prior.Route().Key() != current.Route().Key() {
		return
	}
	// A rail can resolve its new route asynchronously. Carry the user's
	// selection change on that request so a refresh can never add a jump.
	for i, effect := range t.effects {
		req := effect.RegionLoad
		if req == nil || req.FollowKind != "page" {
			continue
		}
		host, ok := current.RegionByID(req.RegionID)
		if !ok {
			continue
		}
		previous, _ := prior.FollowedRecord(host)
		selected, _ := current.FollowedRecord(host)
		if selected.Ref() == req.TargetRef && selected.Ref() != previous.Ref() {
			navigation := *req
			navigation.Navigation = true
			t.effects[i].RegionLoad = &navigation
		}
	}
}

func (p *Prototype) stepJumpBack(rs values.RunState, _ values.Args) values.RunState {
	return p.stepJump(rs, values.Screen.JumpBackLocation)
}

func (p *Prototype) stepJumpForward(rs values.RunState, _ values.Args) values.RunState {
	return p.stepJump(rs, values.Screen.JumpForwardLocation)
}

func (p *Prototype) stepJump(rs values.RunState, move func(values.Screen) (values.Screen, values.JumpLocation, bool)) values.RunState {
	if rs.Screen().Top().Z() > 0 {
		return rs
	}
	next, loc, ok := move(rs.Screen())
	if !ok {
		return rs
	}
	if tab, exists := next.TabForRoute(loc.Base); exists {
		activated := p.activateLiveTab(rs, next, tab, false)
		if err := activated.Err(); err != nil {
			return rs.Fail(err)
		}
		next = activated.Screen()
	} else {
		page, err := p.openPageForScreen(loc.Base)
		if err != nil {
			return rs.Fail(err)
		}
		next = next.ActivateRoutePage(page)
	}
	restored, err := next.RestoreJumpLocation(loc, p.openPageForScreen)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(restored)
}
