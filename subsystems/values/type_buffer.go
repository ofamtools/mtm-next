package values

import (
	"slices"
	"strings"
)

// TypeBuffer is the printable text awaiting a filter or binding replay decision.
func (r Region) TypeBuffer() string {
	var text strings.Builder
	for _, key := range r.typeBuffer {
		if key.Text != "" {
			text.WriteString(key.Text)
		} else {
			text.WriteString(key.Key)
		}
	}
	return text.String()
}

// TypeBufferKeys returns a detached snapshot of the original events.
func (r Region) TypeBufferKeys() []KeyEvent { return slices.Clone(r.typeBuffer) }

// PushTypeBuffer appends an event without mutating an earlier Region value.
func (r Region) PushTypeBuffer(key KeyEvent) Region {
	r.typeBuffer = append(slices.Clone(r.typeBuffer), key)
	return r
}

func (r Region) PopTypeBuffer() Region {
	if len(r.typeBuffer) > 0 {
		r.typeBuffer = slices.Clone(r.typeBuffer[:len(r.typeBuffer)-1])
	}
	return r
}

func (r Region) ClearTypeBuffer() Region { r.typeBuffer = nil; return r }

// BufferToFilter replaces the filter draft with the buffered text.
func (r Region) BufferToFilter() Region {
	text := r.TypeBuffer()
	r = r.ClearTypeBuffer().OpenFilter()
	return r.UpdateInput(func(input TextInput) TextInput { return input.Clear().Insert(text) })
}

func (r Region) searchCapability(search func(Region, Args) Region) Capability {
	return Capability{Name: "picker.search", Hint: "type list keys", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
		page, _ := rs.Screen().Top().Page().FocusedLeaf()
		mode := "buffer"
		if settings := page.Settings(); settings != nil {
			mode = settings.String("list.typeBuffer.mode", mode)
		}
		return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
			switch mode {
			case "off":
				return cur
			case "instant-filter":
				return search(cur, args)
			default:
				switch args.String("action", "type") {
				case "backspace":
					return cur.PopTypeBuffer()
				case "clear":
					return cur.ClearTypeBuffer()
				}
				text := args.String("text", "")
				if text == "" {
					return cur
				}
				key, ok := args["event"].(KeyEvent)
				if !ok {
					key = KeyEvent{Key: args.String("key", text), Text: text}
				}
				return cur.PushTypeBuffer(key)
			}
		}))
	}}
}

func (r Region) bufferCapabilities() []Capability {
	return []Capability{
		r.collectionCapability("list.bufferToFilter", "filter with buffer", func(cur Region, _ Args) Region { return cur.BufferToFilter() }),
		r.collectionCapability("list.bufferBackspace", "delete buffered key", func(cur Region, _ Args) Region { return cur.PopTypeBuffer() }),
		r.collectionCapability("list.bufferClear", "clear key buffer", func(cur Region, _ Args) Region { return cur.ClearTypeBuffer() }),
		{Name: "list.bufferReplay", Hint: "replay buffer as bindings", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			var keys []KeyEvent
			screen := rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { keys = cur.TypeBufferKeys(); return cur.ClearTypeBuffer() })
			rs = rs.WithScreen(screen.WithChord(screen.Chord().Clear()))
			for _, key := range keys {
				key.BindingReplay = true
				rs = rs.WithEffect(Effect{Kind: "key.replay", Key: key})
			}
			return rs
		}},
	}
}
