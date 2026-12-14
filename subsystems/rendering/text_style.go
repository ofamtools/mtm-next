package rendering

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

func (c *recordToneCompiler) textAttributes(tone string, props values.Args) string {
	bold, dim := props.Bool("bold", false), props.Bool("dim", false)
	if !bold && !dim {
		return tone
	}
	if tone == "" {
		tone = "text"
	}
	style := c.frame.Tone(tone)
	style.Bold, style.Dim = style.Bold || bold, style.Dim || dim
	key := fmt.Sprintf("text[%t,%t].%s", bold, dim, tone)
	c.frame.Tones[key] = style
	return key
}
