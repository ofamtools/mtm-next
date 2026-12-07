package navigation

import "ofam.dev/mtm-next/subsystems/values"

type engine struct{}

func (engine) axis(win values.Window) Axis { return values.AxisFromWindow(win) }
