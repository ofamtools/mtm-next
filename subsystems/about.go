package subsystems

import (
	"context"
	"os"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerAboutSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["app.about"] = p.stepAppAbout
	p.pagePreparers["app.about"] = p.aboutPageData
}

func (p *Prototype) stepAppAbout(rs values.RunState, args values.Args) values.RunState {
	view := args.String("view", "about")
	route := values.Route{View: view, Params: values.Map{"prepare": "app.about"}}
	var page values.Page
	var err error
	if p.asyncHost && p.settings.Bool("about.showDiff", true) {
		route.Params["markdown"] = values.MarkdownContent("Comparing running and installed builds…")
		page, err = p.ui.OpenShell(route)
		if err == nil {
			return rs.WithScreen(rs.Screen().OpenTab(page.AwaitLoad()))
		}
	} else {
		page, err = p.LoadPage(context.Background(), route, false)
	}
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().OpenTab(page))
}

func (p *Prototype) aboutPageData(ctx context.Context) values.Map {
	info := values.CurrentAbout()
	if !p.settings.Bool("about.showDiff", true) {
		return values.Map{"markdown": values.MarkdownContent(info.Markdown())}
	}
	executable, _ := os.Executable()
	running := values.RunningBuild(executable)
	installed := filesystem.InstalledBuild(ctx, p.settings.String("app.upgradeTarget", "auto"), executable)
	repos := aboutRepoCandidates(p.settings.String("about.repoPath", ""), executable, installed.BinaryPath)
	diff := collectAboutDiff(ctx, running, installed, repos)
	rows := make([]values.Map, 0, len(diff.Changes))
	for _, change := range diff.Changes {
		text := change.Change + " · " + change.Category + " · " + change.Item + "\n\n" + change.Detail
		rows = append(rows, values.Map{
			"change": change.Change, "category": change.Category, "item": change.Item,
			"detail": change.Detail, "text": text,
		})
	}
	markdown := values.FormatChangelogMarkdown(diff)
	if diff.FromLabel == "" {
		markdown += info.Markdown()
	} else {
		markdown += info.BuildMarkdown()
	}
	return values.Map{"markdown": values.MarkdownContent(markdown), "items": rows}
}
