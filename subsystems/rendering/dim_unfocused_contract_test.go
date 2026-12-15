package rendering

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

// TestUnfocusedPanesReadableByDefaultContract is the locked Step-1 behavioral TDD contract
// for pipeline.run:1e0eda754f68.
func TestUnfocusedPanesReadableByDefaultContract(t *testing.T) {
	t.Run("settings.json defaults ui.dimUnfocused to false and exposes g e Switch metadata", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "config", "defaults", "settings.json"))
		if err != nil {
			t.Fatalf("read settings.json: %v", err)
		}
		var entries []map[string]any
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("parse settings.json: %v", err)
		}
		var found map[string]any
		for _, entry := range entries {
			if entry["key"] == "ui.dimUnfocused" {
				found = entry
				break
			}
		}
		if found == nil {
			t.Fatal("ui.dimUnfocused missing from settings.json")
		}
		if val, ok := found["value"].(bool); !ok || val {
			t.Fatalf("ui.dimUnfocused default value = %v, want false so unfocused panes remain readable", found["value"])
		}
		if label, _ := found["switchLabel"].(string); label == "" {
			t.Fatal("ui.dimUnfocused missing switchLabel for g e universal Switches")
		}
		if group, _ := found["switchGroup"].(string); group == "" {
			t.Fatal("ui.dimUnfocused missing switchGroup for g e universal Switches")
		}
	})

	t.Run("workbench default keeps active glow without faint dimming on unfocused panes", func(t *testing.T) {
		size := values.Size{Width: 60, Height: 9}
		tree := workbenchTree(size)
		r, _ := bundledThemes(t, statusThemeSettings{"theme": "abyssal-teal"})
		theme := r.Resolve("")
		if _, dimmed := theme.Tones[panelUnfocusedTone]; dimmed {
			t.Fatalf("default workbench theme still includes %q tone; unfocused panes should not dim by default", panelUnfocusedTone)
		}
		frame, err := r.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
		if err != nil {
			t.Fatal(err)
		}
		focus := rgbSGR(t, "38", theme.Color("focus"))
		active, _ := frame.Layout().RectOf("active")
		resting, _ := frame.Layout().RectOf("resting")
		if _, border := cellStyle(t, frame, active.X, active.Y+1, focus); !border {
			t.Error("active pane lost focus border glow")
		}
		if faint, _ := cellStyle(t, frame, resting.X+2, resting.Y+1, focus); faint {
			t.Error("unfocused pane text is dimmed by default")
		}
	})

	t.Run("explicit ui.dimUnfocused true opt-in still dims unfocused panes", func(t *testing.T) {
		size := values.Size{Width: 60, Height: 9}
		tree := workbenchTree(size)
		r, _ := bundledThemes(t, statusThemeSettings{"theme": "abyssal-teal", "ui.dimUnfocused": true})
		theme := r.Resolve("")
		if _, dimmed := theme.Tones[panelUnfocusedTone]; !dimmed {
			t.Fatalf("explicit ui.dimUnfocused=true should restore %q tone", panelUnfocusedTone)
		}
		frame, err := r.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
		if err != nil {
			t.Fatal(err)
		}
		focus := rgbSGR(t, "38", theme.Color("focus"))
		resting, _ := frame.Layout().RectOf("resting")
		if faint, _ := cellStyle(t, frame, resting.X+2, resting.Y+1, focus); !faint {
			t.Error("explicit ui.dimUnfocused=true did not dim unfocused pane")
		}
	})
}
