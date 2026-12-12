package subsystems

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
)

// Registers are ordinary register records, one per name, so the Registers
// page lists them and any form edits them.
const (
	registerKind    = "register"
	registerUnnamed = `"`
	registerYank    = "0"
	registerPath    = "%"
	registerCommand = ":"

	registerClipboard = "+"
)

// registerIDs spells the punctuation names as record ids.
var registerIDs = map[string]string{
	registerUnnamed: "unnamed", registerPath: "path", registerCommand: "command",
	registerClipboard: "clipboard", "*": "selection", "/": "filter", "-": "small-delete", ".": "insert",
}

func registerRef(name string) values.Ref {
	id, ok := registerIDs[name]
	if !ok {
		id = name
	}
	return values.Ref{Kind: registerKind, ID: id}
}

// registerName is the one-character name of the register ref names.
func registerName(ref values.Ref) string {
	for name, id := range registerIDs {
		if id == ref.ID {
			return name
		}
	}
	return ref.ID
}

// holdsRelation links a register to the records its value stands for.
const holdsRelation = "holds"

// setRegister stores value under a one-character register name.
func (p *Prototype) setRegister(name string, value clipboard.Value) error {
	if len([]rune(name)) != 1 {
		return fmt.Errorf("Register name %q is not one character", name)
	}
	refs := value.Refs()
	fields := values.Map{
		"name": name, "value": value.Text(), "valueKind": value.Kind(), "origin": value.Origin(), "yankedField": value.Field(),
		"cut": value.Cut(), "linewise": len(value.Lines()) > 1, "refCount": len(refs),
	}
	rec, err := p.records.Load(registerRef(name))
	if errors.Is(err, data.ErrNotFound) {
		fields["id"] = registerRef(name).ID
		rec, err = p.records.Create(registerKind, fields)
	} else if err == nil {
		_, err = rec.Patch(fields)
	}
	if err != nil {
		return err
	}
	return p.holdRecords(rec, refs)
}

// holdRecords makes refs exactly the records register rec holds.
func (p *Prototype) holdRecords(rec values.Record, refs []values.Ref) error {
	held, err := heldRecords(rec)
	if err != nil || slices.Equal(held, refs) {
		return err
	}
	for _, ref := range held {
		if _, err := rec.Unrelate(holdsRelation, ref); err != nil {
			return err
		}
	}
	for _, ref := range refs {
		if _, err := rec.Relate(holdsRelation, ref); err != nil {
			return err
		}
	}
	return nil
}

func heldRecords(rec values.Record) ([]values.Ref, error) {
	edges, err := rec.Relations()
	if err != nil {
		return nil, err
	}
	var refs []values.Ref
	for _, edge := range edges {
		if edge.Kind == holdsRelation && edge.Direction == "outgoing" {
			refs = append(refs, edge.Target)
		}
	}
	return refs, nil
}

// register reads a register; an unset one is empty. "+ is read from the system
// clipboard.
func (p *Prototype) register(name string) (clipboard.Value, error) {
	value, err := p.storedRegister(name)
	if err == nil && name == registerClipboard {
		return p.clipboard.Read(value)
	}
	return value, err
}

func (p *Prototype) storedRegister(name string) (clipboard.Value, error) {
	rec, err := p.records.Load(registerRef(name))
	if errors.Is(err, data.ErrNotFound) {
		return clipboard.Value{}, nil
	}
	if err != nil {
		return clipboard.Value{}, err
	}
	refs, err := heldRecords(rec)
	fields := values.Args(rec.Raw())
	return clipboard.NewValue(clipboard.ValueSpec{
		Text: fields.String("value", ""), Kind: fields.String("valueKind", ""), Field: fields.String("yankedField", ""),
		Origin: fields.String("origin", ""), Cut: fields.Bool("cut", false), Refs: refs,
	}), err
}

// yankRegister stores a yank: "0 holds it and the unnamed register mirrors it.
func (p *Prototype) yankRegister(value clipboard.Value) error {
	if err := p.setRegister(registerYank, value.Copied()); err != nil {
		return err
	}
	return p.setRegister(registerUnnamed, value)
}

func (p *Prototype) stepRegisterYank(rs values.RunState, args values.Args) values.RunState {
	text := args.String("value", "")
	value := clipboard.NewValue(clipboard.ValueSpec{Text: text, Origin: args.String("origin", "")})
	var err error
	if name := args.String("reg", ""); name != "" && name != registerUnnamed {
		err = p.setRegister(name, value)
	} else {
		err = p.yankRegister(value)
	}
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().AtRev(p.reader.Rev())).WithValue("", text)
}

// stepRegisterInsert types a register into the focused text input. The key
// that follows ctrl+r arrives as "char"; "reg" names the register outright.
func (p *Prototype) stepRegisterInsert(rs values.RunState, args values.Args) values.RunState {
	name := args.String("reg", args.String("char", registerUnnamed))
	value, err := p.register(name)
	if err != nil {
		return rs.Fail(err)
	}
	text := strings.TrimRight(value.Text(), "\n")
	if text == "" {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Register " + name + " is empty", Tone: "warning"}))
	}
	return rs.Invoke(values.Command{Verb: "text.insert", Args: values.Args{"text": text}})
}
