package main

import (
	"regexp"
	"strings"
	"testing"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/ochazuke/ui"
)

const (
	enterKey  = '\r'
	escapeKey = '\x1b'
)

func pickerFixture() *launchPicker {
	return newLaunchPicker(discoverTargets(launchTestPrefix, []filesystem.TrialWorktree{
		trialWorktree("/w/alpha", "feat/alpha"), trialWorktree("/w/much-longer-name", "work/beta"), trialWorktree("/w/gamma", "gamma"),
	}, nil))
}

// press sends keys and reports whether the last one ended the program.
func press(t *testing.T, p *launchPicker, keys ...tea.KeyPressMsg) bool {
	t.Helper()
	quit := false
	for _, key := range keys {
		_, cmd := p.Update(key)
		quit = cmd != nil
	}
	return quit
}

func typed(text string) []tea.KeyPressMsg {
	var keys []tea.KeyPressMsg
	for _, r := range text {
		keys = append(keys, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return keys
}

func TestLaunchPickerFocusThenEnter(t *testing.T) {
	p := pickerFixture()
	if press(t, p, typed("jjk")...) {
		t.Fatal("moving ended the picker")
	}
	if !press(t, p, tea.KeyPressMsg{Code: enterKey}) {
		t.Fatal("Enter did not end the picker")
	}
	if target, ok := p.Selection(); !ok || target.slug != "much-longer-name" {
		t.Errorf("selection = %+v, %t", target, ok)
	}
}

func TestLaunchPickerCancels(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{
		"q": typed("q")[0], "esc": {Code: escapeKey}, "ctrl+c": {Code: 'c', Mod: 4},
	} {
		p := pickerFixture()
		if !press(t, p, key) {
			t.Errorf("%s did not end the picker", name)
		}
		if _, ok := p.Selection(); ok {
			t.Errorf("%s chose a target", name)
		}
	}
}

func TestLaunchPickerFilterTakesCommandLetters(t *testing.T) {
	p := pickerFixture()
	if press(t, p, typed("/gamma")...) || p.picker.Query != "gamma" {
		t.Fatalf("query = %q", p.picker.Query)
	}
	if press(t, p, tea.KeyPressMsg{Code: enterKey}) || p.picker.Filtering {
		t.Fatal("Enter in the filter must only return to the list")
	}
	press(t, p, tea.KeyPressMsg{Code: enterKey})
	if target, ok := p.Selection(); !ok || target.slug != "gamma" {
		t.Errorf("selection = %+v, %t", target, ok)
	}
}

func TestLaunchPickerKeysAndTonesExist(t *testing.T) {
	theme := ui.DefaultDarkTheme()
	for _, state := range []string{stateFresh, stateStale, stateMissing, stateUnknown} {
		tone := launchPickerData.Tones[state]
		if _, ok := theme.Tones[tone]; !ok {
			t.Errorf("state %s has tone %q, which the theme does not define", state, tone)
		}
	}
	if len(launchPickerData.Columns) != len(targetCells(launchTarget{})) {
		t.Errorf("%d columns for %d cells", len(launchPickerData.Columns), len(targetCells(launchTarget{})))
	}
	for mode, keys := range launchPickerData.Keys {
		if launchPickerData.Hints[mode] == "" || keys["ctrl+c"] != "app.quit" {
			t.Errorf("mode %s lacks a hint or a way out", mode)
		}
	}
}

func TestLaunchPickerColorsRowsAndAlignsColumns(t *testing.T) {
	p := pickerFixture()
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 20})
	content := p.View().Content
	plain := regexp.MustCompile(`\x1b\[[0-9;:]*m`).ReplaceAllString(content, "")
	branch := -1
	for _, line := range strings.Split(plain, "\n") {
		for _, name := range []string{"BRANCH", "feat/alpha", "work/beta"} {
			column := strings.Index(line, name)
			if column < 0 {
				continue
			}
			column = len([]rune(line[:column]))
			if branch < 0 {
				branch = column
			}
			if column != branch {
				t.Errorf("%s starts at column %d, want %d\n%s", name, column, branch, plain)
			}
		}
	}
	if branch < 0 {
		t.Fatalf("no rows drawn:\n%s", plain)
	}
	if fresh, stale := p.theme.SGR("success"), p.theme.SGR("warning"); fresh == "" || fresh == stale {
		t.Error("states share one color")
	}
}
