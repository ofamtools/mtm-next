// Package clipboard holds what a yank is: its value, the formats a record can
// be yanked in, and the system clipboard a yank is mirrored onto. The
// registers themselves are ordinary register records.
package clipboard

// Host is the machine's clipboard.
type Host interface {
	Copy(text string) error
	Read() (string, error)
}

// Clipboard is the system clipboard. Without a host it holds nothing.
type Clipboard struct{ engine *engine }

// New returns the system clipboard behind host, which may be nil.
func New(host Host) *Clipboard { return &Clipboard{engine: &engine{host: host}} }

// Copy puts v's text on the system clipboard and reports whether there is one.
func (c *Clipboard) Copy(v Value) (bool, error) { return c.engine.copy(v) }

// Read returns what the system clipboard holds. last is the value copied there
// most recently: while the text is unchanged it keeps its records.
func (c *Clipboard) Read(last Value) (Value, error) { return c.engine.read(last) }
