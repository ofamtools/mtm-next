package subsystems

import (
	"ofam.dev/mtm-next/subsystems/navigation"
	"ofam.dev/mtm-next/subsystems/values"
)

// prototypeAppRoot provides root app-level capabilities.
type prototypeAppRoot struct {
	proto *Prototype
}

func (a prototypeAppRoot) NounKind() string  { return "app" }
func (a prototypeAppRoot) Title() string     { return "Matomeru" }
func (a prototypeAppRoot) LocalMode() string { return "" }
func (a prototypeAppRoot) Ref() values.Ref   { return values.Ref{Kind: "app", ID: "root"} }

func (a prototypeAppRoot) Capabilities() []values.Capability {
	return []values.Capability{
		a.screenCap("app.cancel", "cancel", navigation.CancelOverlay),
		a.openTabCap("app.openTasks", "tasks", a.proto.tasksRoute),
		a.openTabCap("app.openPortal", "project portal", routeFor("portal", "")),
		a.openTabCap("app.openPanes", "live panes", routeFor("panes", "")),
		a.screenCap("app.clearToasts", "clear toasts", values.Screen.ClearToasts),
		a.capability("app.quit", "quit", func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithEffect(values.Effect{Kind: "quit"})
		}),
	}
}

func (a prototypeAppRoot) screenCap(name, hint string, change func(values.Screen) values.Screen) values.Capability {
	return a.capability(name, hint, func(rs values.RunState, _ values.Args) values.RunState {
		return rs.WithScreen(change(rs.Screen()))
	})
}

func (a prototypeAppRoot) openTabCap(name, hint string, route func() values.Route) values.Capability {
	return a.capability(name, hint, func(rs values.RunState, _ values.Args) values.RunState {
		target, err := a.proto.config.DefaultPageRoute(route(), a.proto.settings)
		if err != nil {
			return rs.Fail(err)
		}
		screen := rs.Screen()
		if tab, exists := screen.TabForRoute(target); exists {
			return a.proto.activateLiveTab(rs, screen, tab, true)
		}
		page, err := a.proto.openPageForScreen(target)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithScreen(screen.OpenTab(page))
	})
}

func (a prototypeAppRoot) capability(name, hint string, apply func(values.RunState, values.Args) values.RunState) values.Capability {
	return values.Capability{Name: name, Hint: hint, Owner: a.Ref(), Apply: apply}
}

func routeFor(view, kind string) func() values.Route {
	return func() values.Route {
		if kind == "" {
			return values.Route{View: view}
		}
		return values.Route{View: view, Params: values.Map{"kind": kind}}
	}
}
