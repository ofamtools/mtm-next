// Package clipboard holds the session's registers and mirrors each yank onto
// the system clipboard. Registers read and edit as records of the register
// noun (Reader), so they list, show and edit like any other record.
package clipboard

import "ofam.dev/mtm-next/subsystems/values"

// Kind is the noun a register reads as.
const Kind = "register"

// Register names with a fixed meaning; a to z are free for the caller.
const (
	Unnamed  = `"` // the last yank, or the last cut
	LastYank = "0"
	System   = "+" // the system clipboard
)

// Host is the system clipboard the registers mirror onto.
type Host interface {
	Copy(text string) error
	Read() (string, error)
}

// Clipboard is the clipboard subsystem's entry point.
type Clipboard struct{ engine *engine }

// New returns empty registers over host; a nil host keeps yanks in the
// registers only. schema answers the register noun's schema.
func New(host Host, schema func(kind string) (values.Schema, bool)) *Clipboard {
	return &Clipboard{engine: newEngine(host, schema)}
}

// Yank stores v in the unnamed register, "0 and, when named, register name.
func (c *Clipboard) Yank(v Value, name string) { c.engine.yank(v, name) }

// Share puts v on the system clipboard and in "+. Without a host it reports
// false: the value is in the registers only.
func (c *Clipboard) Share(v Value) (bool, error) { return c.engine.share(v) }

// Value returns what register name holds. "+ is read from the system
// clipboard, and keeps the records of the yank that put it there.
func (c *Clipboard) Value(name string) (Value, error) { return c.engine.value(name) }

// Moved turns the cut in register name into a copy, once it was pasted.
func (c *Clipboard) Moved(name string) { c.engine.moved(name) }

// Names returns the registers that hold something, in name order.
func (c *Clipboard) Names() []string { return c.engine.names() }

// Reader returns the registers as records.
func (c *Clipboard) Reader() values.GraphReader { return c.engine }
