package webproto

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

var layerTitles = map[string]string{
	"L0": "L0 — Shell",
	"L1": "L1 — Surfaces",
	"L2": "L2 — Regions & Bars",
	"L3": "L3 — Components",
	"L4": "L4 — Controls & Actions",
}

func renderLayeredMapMarkdown(snap SpecSnapshot) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Layered UI Element Map\n\n")
	fmt.Fprintf(&b, "- **Spec Version:** `v%d`\n", snap.Version)
	fmt.Fprintf(&b, "- **Updated:** `%s`\n", snap.UpdatedAt)
	fmt.Fprintf(&b, "- **Total Elements:** `%d`\n\n", len(snap.Elements))

	byLayer := make(map[string][]ElementSpec, len(validLayers))
	for _, el := range snap.Elements {
		byLayer[el.Layer] = append(byLayer[el.Layer], el)
	}

	b.WriteString("## Layer Summary\n\n")
	b.WriteString("| Layer | Elements |\n")
	b.WriteString("| --- | --- |\n")
	for _, layer := range validLayers {
		fmt.Fprintf(&b, "| %s | %d |\n", layerTitles[layer], len(byLayer[layer]))
	}
	b.WriteString("\n")

	for _, layer := range validLayers {
		items := byLayer[layer]
		fmt.Fprintf(&b, "## %s\n\n", layerTitles[layer])
		if len(items) == 0 {
			b.WriteString("_No elements in this layer._\n\n")
			continue
		}
		for _, el := range items {
			fmt.Fprintf(&b, "### `%s` — %s\n\n", el.ID, el.Label)
			parent := el.ParentID
			if parent == "" {
				parent = "(root)"
			}
			fmt.Fprintf(&b, "- **Kind:** `%s` | **Parent:** `%s`\n", el.Kind, parent)
			if el.Description != "" {
				fmt.Fprintf(&b, "- **Description:** %s\n", el.Description)
			}
			writePropertiesMarkdown(&b, el.Properties)
			writeBehaviorsMarkdown(&b, el.Behaviors)
			b.WriteString("\n")
		}
	}

	return b.String()
}

func writePropertiesMarkdown(b *strings.Builder, props map[string]any) {
	if len(props) == 0 {
		b.WriteString("- **Properties:** _none_\n")
		return
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	b.WriteString("- **Properties:**\n")
	for _, k := range keys {
		raw, err := json.Marshal(props[k])
		val := fmt.Sprintf("%v", props[k])
		if err == nil {
			val = string(raw)
		}
		fmt.Fprintf(b, "  - `%s`: `%s`\n", k, val)
	}
}

func writeBehaviorsMarkdown(b *strings.Builder, behaviors []BehaviorSpec) {
	if len(behaviors) == 0 {
		b.WriteString("- **Behaviors:** _none_\n")
		return
	}
	b.WriteString("- **Behaviors:**\n")
	for _, beh := range behaviors {
		header := beh.Trigger
		if beh.ID != "" {
			header = fmt.Sprintf("%s (`%s`)", beh.Trigger, beh.ID)
		}
		fmt.Fprintf(b, "  - **Trigger:** %s\n", header)
		if beh.APICall != nil {
			fmt.Fprintf(b, "    - **API Call:** `%s %s`\n", beh.APICall.Method, beh.APICall.Path)
			if len(beh.APICall.PayloadTemplate) > 0 {
				if raw, err := json.Marshal(beh.APICall.PayloadTemplate); err == nil {
					fmt.Fprintf(b, "    - **Payload:** `%s`\n", string(raw))
				}
			}
		}
		if len(beh.ControlFlow) > 0 {
			steps := make([]string, len(beh.ControlFlow))
			for i, step := range beh.ControlFlow {
				steps[i] = "`" + string(step) + "`"
			}
			fmt.Fprintf(b, "    - **Control Flow:** %s\n", strings.Join(steps, " -> "))
		}
	}
}
