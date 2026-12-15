package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"strings"
	"unicode/utf8"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/picker"
)

const launchPickerID = "launch.picker"

//go:embed launch_picker.json
var launchPickerJSON []byte

// launchPickerSpec is the picker's text, columns, tones and keys.
type launchPickerSpec struct {
	Title       string            `json:"title"`
	Placeholder string            `json:"placeholder"`
	Hints       map[string]string `json:"hints"`
	Tones       map[string]string `json:"tones"`
	Columns     []struct {
		Title string `json:"title"`
		Max   int    `json:"max"`
	} `json:"columns"`
	Keys map[string]map[string]string `json:"keys"`
}

var launchPickerData = mustLaunchPickerSpec()

func mustLaunchPickerSpec() launchPickerSpec {
	var spec launchPickerSpec
	if err := json.Unmarshal(launchPickerJSON, &spec); err != nil {
		panic("launch_picker.json: " + err.Error())
	}
	filter := map[string]string{}
	for _, binding := range input.ReadlineBindings("", "") {
		if len(binding.Keys) == 1 {
			filter[binding.Keys[0]] = binding.Command
		}
	}
	for key, command := range spec.Keys["filter"] {
		filter[key] = command
	}
	spec.Keys["filter"] = filter
	return spec
}

// targetCells are a target's values under the spec's columns.
func targetCells(target launchTarget) []string {
	return []string{target.state, target.slug, target.Title(), target.Commit(), target.reason}
}

// alignTargets lays targets out so each column starts at one position. The
// first row holds the titles. capped shortens long cells to the column's max.
func alignTargets(targets []launchTarget, capped bool) []string {
	columns := launchPickerData.Columns
	rows := make([][]string, 1, len(targets)+1)
	for _, column := range columns {
		rows[0] = append(rows[0], column.Title)
	}
	for _, target := range targets {
		rows = append(rows, targetCells(target))
	}
	widths := make([]int, len(columns))
	for _, row := range rows {
		for i, cell := range row {
			if limit := columns[i].Max; capped && limit > 0 && utf8.RuneCountInString(cell) > limit {
				cell = string([]rune(cell)[:limit-1]) + "…"
				row[i] = cell
			}
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	lines := make([]string, len(rows))
	for r, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			line.WriteString(cell)
			if i < len(row)-1 {
				line.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell)+2))
			}
		}
		lines[r] = line.String()
	}
	return lines
}

// launchPicker chooses one target. It is the whole program while it runs.
type launchPicker struct {
	picker        *picker.Model
	renderer      *ui.Renderer
	theme         ui.Theme
	header        string
	width, height int
	chosen        *launchTarget
}

func newLaunchPicker(targets []launchTarget) *launchPicker {
	lines := alignTargets(targets, true)
	items := make([]picker.Item, len(targets))
	for i, target := range targets {
		items[i] = picker.Item{
			ID: target.slug, Title: lines[i+1], RowToken: launchPickerData.Tones[target.state], Data: target,
			Keywords: []string{target.slug, target.Title()},
		}
	}
	model := picker.New(launchPickerData.Title, items)
	model.Placeholder = launchPickerData.Placeholder
	return &launchPicker{
		picker: model, renderer: ui.NewRenderer(ui.DefaultCacheEntries), theme: ui.DefaultDarkTheme(),
		header: lines[0], width: 100, height: 24,
	}
}

// Init implements tea.Model.
func (p *launchPicker) Init() tea.Cmd { return nil }

func (p *launchPicker) mode() string {
	if p.picker.Filtering {
		return "filter"
	}
	return "browse"
}

// Update implements tea.Model.
func (p *launchPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.PasteMsg:
		return p.run(core.Command{ID: input.CmdInsert, Args: map[string]any{"text": msg.Content}})
	case tea.KeyPressMsg:
		if command := launchPickerData.Keys[p.mode()][tea.KeyName(msg)]; command != "" {
			return p.run(core.Command{ID: command})
		}
		if text := msg.Key().Text; text != "" && p.picker.Filtering {
			return p.run(core.Command{ID: input.CmdInsert, Args: map[string]any{"text": text}})
		}
	}
	return p, nil
}

func (p *launchPicker) run(command core.Command) (tea.Model, tea.Cmd) {
	if command.ID == core.CmdAppQuit {
		return p, tea.Quit
	}
	if picked, _ := p.picker.HandleCommand(command); picked != nil {
		target := picked.Data.(launchTarget)
		p.chosen = &target
		return p, tea.Quit
	}
	return p, nil
}

// View implements tea.Model.
func (p *launchPicker) View() tea.View {
	muted := func(text string) string {
		return p.theme.SGR("muted") + string([]rune(text)[:min(p.width, utf8.RuneCountInString(text))]) + "\x1b[0m"
	}
	frame, _ := p.renderer.Render(p.picker.View(launchPickerID), p.theme, launchPickerID, p.width, max(1, p.height-2))
	view := tea.NewView(muted("  "+p.header) + "\n" + frame.ANSI + "\n" + muted(" "+launchPickerData.Hints[p.mode()]))
	view.AltScreen = true
	return view
}

// Selection is the chosen target, or false when the user cancelled.
func (p *launchPicker) Selection() (launchTarget, bool) {
	if p.chosen == nil {
		return launchTarget{}, false
	}
	return *p.chosen, true
}

// pickTarget runs the picker on the terminal.
func pickTarget(ctx context.Context, targets []launchTarget, color bool) (launchTarget, bool, error) {
	env := os.Environ()
	if !color {
		env = append(env, "NO_COLOR=1")
	}
	final, err := tea.RunWith(ctx, newLaunchPicker(targets), env)
	if err != nil {
		return launchTarget{}, false, err
	}
	target, ok := final.(*launchPicker).Selection()
	return target, ok, nil
}
