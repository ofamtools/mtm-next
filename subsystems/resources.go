package subsystems

import (
	"encoding/json"
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepRecordsQuery(rs values.RunState, args values.Args) values.RunState {
	var spec values.QuerySpec
	payload, err := json.Marshal(args)
	if err != nil {
		return rs.Fail(err)
	}
	if err := json.Unmarshal(payload, &spec); err != nil {
		return rs.Fail(err)
	}
	set, err := p.reader.Query(spec)
	return withActionResult(rs, set, err)
}

func (p *Prototype) stepRecordsLoad(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		return rs.Fail(fmt.Errorf("records.load: expected a record ref"))
	}
	rec, err := p.records.Load(ref)
	return withActionResult(rs, rec, err)
}

func (p *Prototype) stepRecordsCreate(rs values.RunState, args values.Args) values.RunState {
	fields, _ := args["fields"].(values.Map)
	kind := args.String("kind", "")
	if kind == "" {
		kind, fields = rs.Screen().Top().Page().CollectionCreateDraft(fields)
		if kind == "" {
			return rs.Fail(fmt.Errorf("records.create: supply a noun kind or focus a noun collection"))
		}
	}
	create := p.records.Create
	if p.config.Owns(kind) {
		create = p.config.Create
	}
	if args["patches"] != nil {
		patches, err := decodePropertyPatches(args["patches"])
		if err != nil {
			return rs.Fail(err)
		}
		if len(patches) > 0 {
			if p.config.Owns(kind) {
				return rs.Fail(fmt.Errorf("records.create: create with patches requires one record store"))
			}
			create = func(kind string, fields values.Map) (values.Record, error) {
				return p.records.CreateWithPatches(kind, fields, patches)
			}
		}
	}
	rec, err := create(kind, fields)
	if err == nil {
		rs = rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()))
	}
	return withActionResult(rs, rec, err)
}

func (p *Prototype) stepRegistryKinds(rs values.RunState, _ values.Args) values.RunState {
	return rs.WithValue("", p.registry.Kinds())
}

func (p *Prototype) stepRegistryPage(rs values.RunState, args values.Args) values.RunState {
	set, err := p.registry.PageForKind(args.String("kind", ""), args.Int("size", 0))
	number := args.Int("page", 1)
	if err == nil && number != 1 {
		set, err = set.GoToPage(number)
	}
	return withActionResult(rs, set, err)
}

func withActionResult(rs values.RunState, value any, err error) values.RunState {
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", value)
}

func (p *Prototype) stepRecordsPatchMany(rs values.RunState, args values.Args) values.RunState {
	patches, err := decodePropertyPatches(args["patches"])
	if err != nil {
		return rs.Fail(err)
	}
	if err := p.records.PatchMany(patches); err != nil {
		return rs.Fail(err)
	}
	return rs
}

func decodePropertyPatches(input any) ([]values.PropertyPatch, error) {
	if patches, ok := input.([]values.PropertyPatch); ok {
		return patches, nil
	}
	raw, ok := input.([]any)
	if !ok {
		return nil, fmt.Errorf("records.patchMany: expected a list of property patches")
	}
	patches := make([]values.PropertyPatch, 0, len(raw))
	for _, value := range raw {
		patch, _ := value.(values.Map)
		ref, ok := values.Args(patch).Ref("ref")
		fields, hasFields := patch["fields"].(values.Map)
		if !ok || !hasFields {
			return nil, fmt.Errorf("records.patchMany: each patch needs a ref and fields")
		}
		patches = append(patches, values.NewPropertyPatch(ref, fields))
	}
	return patches, nil
}

func (p *Prototype) stepRecordsUndo(rs values.RunState, args values.Args) values.RunState {
	scope := p.undoScopeFor(rs.Screen(), args)
	change, err := p.records.UndoScoped(scope)
	if err != nil {
		return rs.Fail(err)
	}
	message := "Nothing to undo"
	if change.Rev() != 0 {
		message = "Undid " + change.Summary()
		screen, err := rs.Screen().ReloadTop()
		if err != nil {
			return rs.Fail(err)
		}
		rs = rs.WithScreen(screen.AtRev(p.reader.Rev()))
	} else if scope.ChangeSet == 0 && !scope.Global {
		if preview, prevErr := p.records.PreviewUndo(scope); prevErr == nil {
			message = undoEmptyMessage(preview.SkippedSummary)
		}
	}
	return rs.WithValue("", change).WithScreen(rs.Screen().Notify(values.Toast{Message: message, Tone: "info"}))
}
