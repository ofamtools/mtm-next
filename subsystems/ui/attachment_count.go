package ui

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

// paramAttachments holds the number of attachments Show reports.
const paramAttachments = "attachments"

// prepareAttachmentCount counts what is attached to the shown record, again
// only when the store changed. ui.attachmentCount=false leaves it out.
func prepareAttachmentCount(in values.ViewInput, prep *viewPreparation) {
	if prep == nil || !values.Args(in.Params).Bool("attachmentCount", true) {
		return
	}
	rec, err := inputRecord(in)
	if err != nil || rec.Reader() == nil {
		return
	}
	in.Params[paramAttachments] = prepareValue(prep, in, paramAttachments, rec.Ref(), rec.Reader().Rev(), func() int {
		count := 0
		for _, other := range rec.Related("attached").Items() {
			if other.Kind() == "attachment" {
				count++
			}
		}
		return count
	})
}

// attachmentCountLabel is the count as Show says it, "" for none.
func attachmentCountLabel(count int) string {
	switch {
	case count <= 0:
		return ""
	case count == 1:
		return "⎘ 1 attachment"
	}
	return fmt.Sprintf("⎘ %d attachments", count)
}
