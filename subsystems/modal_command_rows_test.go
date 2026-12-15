package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestModalCommandRowsEditThroughDetails(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(*testing.T, *subsystems.Prototype) values.Screen
	}{
		{"property rows", func(t *testing.T, p *subsystems.Prototype) values.Screen {
			return listKeys(t, p, actPickerOrigin(p, actPickerTask(t, p)), ";")
		}},
		{"alternate filter rows", func(t *testing.T, p *subsystems.Prototype) values.Screen {
			screen := listKeys(t, p, actPickerOrigin(p, actPickerTask(t, p)), ";", "/")
			screen = prototypeKey(t, p, screen, "paste", "record")
			return listKeys(t, p, screen, "enter")
		}},
		{"resolved filter choice", func(t *testing.T, p *subsystems.Prototype) values.Screen {
			clipCreate(t, p, "attachment", values.Map{"title": "Latest file"})
			screen := naturalPalette(t, p, collectionFixture(t, p), "yank last attachment")
			naturalPreview(t, screen, "yank.primary")
			return listKeys(t, p, screen, "enter")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			picker := tc.open(t, p)
			choice, ok := collectionRegion(t, picker).Selected()
			if !ok || choice.Field("verb").DisplayText() == "" {
				t.Fatalf("no selected command on %s", picker.ActiveRoute().View)
			}
			inspector := commandCollection(t, p, picker, "ui.openDetails", nil)
			assertRouteLayer(t, inspector, "details_modal", 2)
			row, _ := collectionRegion(t, inspector).Selected()
			if row.Ref() != choice.Ref() || row.Field("verb").DisplayText() != choice.Field("verb").DisplayText() {
				t.Fatalf("inspected %s, want command %s", row.Ref(), choice.Ref())
			}
			const label = "Edited command label"
			inspector = commandCollection(t, p, inspector, "record.set", values.Args{
				"record": row.Ref(), "field": "label", "value": label,
			})
			for _, screen := range []values.Screen{inspector, inspector.Pop()} {
				edited, _ := collectionRegion(t, screen).Selected()
				if edited.Ref() != choice.Ref() || edited.Field("label").DisplayText() != label {
					t.Errorf("%s selected %s with label %q, want %s with %q", screen.ActiveRoute().View, edited.Ref(), edited.Field("label").DisplayText(), choice.Ref(), label)
				}
			}
		})
	}
}

func TestModalNestedActInspectsActiveContextRow(t *testing.T) {
	_, p := openPrototypeStore(t)
	origin := actPickerOrigin(p, actPickerTask(t, p))
	outer := listKeys(t, p, origin, ";", "h")
	outerChoice, _ := collectionRegion(t, outer).Selected()
	inner := commandCollection(t, p, outer, "app.actPicker", nil)
	assertRouteLayer(t, inner, "act_picker", 2)
	inner = listKeys(t, p, inner, "h")
	innerChoice, _ := collectionRegion(t, inner).Selected()
	outerTarget := outerChoice.Field("ref").DisplayText()
	innerTarget := innerChoice.Field("ref").DisplayText()
	if innerTarget == "" || innerTarget == outerTarget {
		t.Fatalf("fixture needs two different targets, got %q and %q", outerTarget, innerTarget)
	}
	inspector := commandCollection(t, p, inner, "ui.openDetails", nil)
	assertRouteLayer(t, inspector, "details_modal", 3)
	choice, _ := collectionRegion(t, inspector).Selected()
	if got := choice.Field("ref").DisplayText(); got != innerTarget {
		t.Fatalf("inspected target %q, want active target %q", got, innerTarget)
	}
}
