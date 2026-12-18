// Package promptfeed provides turn-feed filtering, pagination, and deliverable dot classification.
package promptfeed

import (
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// Service queries turns for the Prompt Feed and lazily hydrates pane titles and deliverable dots.
type Service struct {
	reader values.GraphReader
	now    func() time.Time
}

// New constructs a Prompt Feed Service over a GraphReader.
func New(reader values.GraphReader) *Service {
	return &Service{reader: reader, now: time.Now}
}

// NewService constructs a Prompt Feed Service over a GraphReader.
func NewService(reader values.GraphReader) *Service {
	return New(reader)
}
