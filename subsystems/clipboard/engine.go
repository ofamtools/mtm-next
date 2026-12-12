package clipboard

import (
	"maps"
	"slices"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
)

// holds is the relation from a register to each record its value stands for.
const holds = "holds"

// row is one register as stored: its properties and its records.
type row struct {
	fields values.Map
	refs   []values.Ref
}

func rowOf(name string, v Value) row {
	return row{
		fields: values.Map{
			"name": name, "value": v.Text(), "valueKind": v.Kind(), "linewise": len(v.Lines()) > 1,
			"yankedField": v.Field(), "cut": v.Cut(), "origin": v.spec.Origin, "source": "runtime",
		},
		refs: v.Refs(),
	}
}

func (r row) value() Value {
	fields := values.Args(r.fields)
	return NewValue(ValueSpec{
		Text: fields.String("value", ""), Kind: fields.String("valueKind", ""), Field: fields.String("yankedField", ""),
		Origin: fields.String("origin", ""), Cut: fields.Bool("cut", false), Refs: r.refs,
	})
}

type engine struct {
	host   Host
	schema func(string) (values.Schema, bool)

	mu   sync.RWMutex
	rows map[string]row
	rev  int64
}

func newEngine(host Host, schema func(string) (values.Schema, bool)) *engine {
	return &engine{host: host, schema: schema, rows: map[string]row{}}
}

func (e *engine) put(name string, v Value) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rows[name] = rowOf(name, v)
	e.rev++
}

func (e *engine) yank(v Value, name string) {
	e.put(Unnamed, v)
	e.put(LastYank, v.Copied())
	if name != "" && name != Unnamed && name != LastYank && name != System {
		e.put(name, v)
	}
}

func (e *engine) share(v Value) (bool, error) {
	if e.host == nil {
		return false, nil
	}
	if err := e.host.Copy(v.Text()); err != nil {
		return false, err
	}
	e.put(System, v.Copied())
	return true, nil
}

func (e *engine) row(name string) (row, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	stored, ok := e.rows[name]
	return row{fields: maps.Clone(stored.fields), refs: slices.Clone(stored.refs)}, ok
}

func (e *engine) value(name string) (Value, error) {
	stored, _ := e.row(name)
	v := stored.value()
	if name != System || e.host == nil {
		return v, nil
	}
	text, err := e.host.Read()
	if err != nil || text == v.Text() {
		return v, err
	}
	return NewValue(ValueSpec{Text: text, Origin: "system clipboard"}), nil
}

func (e *engine) moved(name string) {
	if stored, ok := e.row(name); ok && stored.value().Cut() {
		e.put(name, stored.value().Copied())
	}
}

func (e *engine) names() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var names []string
	for name, stored := range e.rows {
		if !stored.value().Empty() {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
