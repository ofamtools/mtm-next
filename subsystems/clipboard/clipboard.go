// Package clipboard holds what a yank is: its value, the formats a record can
// be yanked in, and the system clipboard a yank is mirrored onto. The
// registers themselves are ordinary register records.
package clipboard

// Host is the machine's clipboard.
type Host interface {
	Copy(text string) error
	Read() (string, error)
}

// MediaHost is a Host whose clipboard can also hold a copied file or an image.
type MediaHost interface {
	// File is the path of the copied file, "" when there is none.
	File() string
	// Image is the copied image and its file extension, nil when there is none.
	Image() ([]byte, string)
}

// Media is what the clipboard holds beside text: a file, an image, or neither.
type Media struct {
	File  string
	Image []byte
	Ext   string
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

// Media returns the file or image on the system clipboard. A copied file wins
// over the icon that comes with it.
func (c *Clipboard) Media() Media { return c.engine.media() }

// PasteMedia returns media accompanying text in a host paste. An empty paste
// may carry only media. For text-bearing pastes, check the clipboard text so
// an unrelated clipboard item cannot replace a terminal-supplied paste.
func (c *Clipboard) PasteMedia(text string) Media {
	if _, ok := c.engine.host.(MediaHost); !ok {
		return Media{}
	}
	if text != "" {
		current, err := c.engine.host.Read()
		if err != nil || current != text {
			return Media{}
		}
	}
	return c.Media()
}
