package subsystems

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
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
)

// registerIDs spells the punctuation names as record ids.
var registerIDs = map[string]string{
	registerUnnamed: "unnamed", registerPath: "path", registerCommand: "command",
	"+": "clipboard", "*": "selection", "/": "filter", "-": "small-delete", ".": "insert",
}

func registerRef(name string) values.Ref {
	id, ok := registerIDs[name]
	if !ok {
		id = name
	}
	return values.Ref{Kind: registerKind, ID: id}
}

// setRegister stores value under a one-character register name.
func (p *Prototype) setRegister(name, value, origin string) error {
	if len([]rune(name)) != 1 {
		return fmt.Errorf("Register name %q is not one character", name)
	}
	fields := values.Map{"name": name, "value": value, "valueKind": "text", "origin": origin}
	rec, err := p.records.Load(registerRef(name))
	if errors.Is(err, data.ErrNotFound) {
		fields["id"] = registerRef(name).ID
		_, err = p.records.Create(registerKind, fields)
		return err
	}
	if err != nil {
		return err
	}
	_, err = rec.Patch(fields)
	return err
}

// register reads a register's text; an unset register is empty.
func (p *Prototype) register(name string) string {
	rec, err := p.records.Load(registerRef(name))
	if err != nil {
		return ""
	}
	return rec.Field("value").DisplayText()
}

// yankRegister stores a yank: "0 holds it and the unnamed register mirrors it.
func (p *Prototype) yankRegister(value, origin string) error {
	if err := p.setRegister(registerYank, value, origin); err != nil {
		return err
	}
	return p.setRegister(registerUnnamed, value, origin)
}

func (p *Prototype) stepRegisterYank(rs values.RunState, args values.Args) values.RunState {
	value := args.String("value", "")
	var err error
	if name := args.String("reg", ""); name != "" && name != registerUnnamed {
		err = p.setRegister(name, value, args.String("origin", ""))
	} else {
		err = p.yankRegister(value, args.String("origin", ""))
	}
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().AtRev(p.reader.Rev())).WithValue("", value)
}

// stepRegisterInsert types a register into the focused text input. The key
// that follows ctrl+r arrives as "char"; "reg" names the register outright.
func (p *Prototype) stepRegisterInsert(rs values.RunState, args values.Args) values.RunState {
	name := args.String("reg", args.String("char", registerUnnamed))
	text := strings.TrimRight(p.register(name), "\n")
	if text == "" {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Register " + name + " is empty", Tone: "warning"}))
	}
	return rs.Invoke(values.Command{Verb: "text.insert", Args: values.Args{"text": text}})
}
