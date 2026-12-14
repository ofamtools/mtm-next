package values

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type containerStep struct {
	Key    string
	Label  string
	Field  Field
	Cursor int
}

// InContainer reports whether this region is currently drilled into a nested list or object.
func (r Region) InContainer() bool {
	return len(r.activeContainerPath()) > 0
}

// ContainerDepth returns the current nested container depth (0 when at root record).
func (r Region) ContainerDepth() int {
	return len(r.activeContainerPath())
}

// ContainerKind returns "list", "object", or "" for the currently entered container.
func (r Region) ContainerKind() string {
	steps := r.activeContainerPath()
	if len(steps) == 0 {
		return ""
	}
	root, ok := r.Selected()
	if !ok {
		return ""
	}
	return stepContainerKind(root, steps)
}

// ContainerTrail returns the breadcrumb segments when drilled into a container,
// e.g. ["verb:work.dispatch", "composedOf", "[1]", "args"].
func (r Region) ContainerTrail() []string {
	steps := r.activeContainerPath()
	if len(steps) == 0 {
		return nil
	}
	root, ok := r.Selected()
	if !ok {
		return nil
	}
	rootLabel := root.Ref().String()
	if rootLabel == "" {
		rootLabel = root.HumanTitle()
	}
	out := make([]string, 0, len(steps)+1)
	out = append(out, rootLabel)
	for _, step := range steps {
		out = append(out, step.Label)
	}
	return out
}

// ContainerFacts returns truthful read-only facts for the region's container state.
func (r Region) ContainerFacts() Map {
	steps := r.activeContainerPath()
	inContainer := len(steps) > 0
	depth := len(steps)
	containerKind := ""
	isContainer := false
	if activeRec, ok := r.ActiveDetailRecord(); ok {
		if inContainer {
			if root, ok := r.Selected(); ok {
				containerKind = stepContainerKind(root, steps)
			}
		}
		fields := r.containerFields(activeRec)
		if len(fields) > 0 {
			focused := fields[min(max(0, r.formField), len(fields)-1)]
			isContainer = focused.IsContainer()
		}
	}
	return Map{
		"isContainer":    isContainer,
		"inContainer":    inContainer,
		"containerKind":  containerKind,
		"containerDepth": depth,
	}
}

func (r Region) containerFields(record Record) []Field {
	if r.kind == RegionForm {
		return record.Fields()
	}
	return record.DetailFields()
}

// ActiveDetailRecord returns the synthetic nested Record when inside a container,
// or the region's root Selected Record otherwise.
func (r Region) ActiveDetailRecord() (Record, bool) {
	root, ok := r.Selected()
	if !ok {
		return Record{}, false
	}
	steps := r.activeContainerPath()
	if len(steps) == 0 {
		return root, true
	}
	return projectContainerRecord(root, steps), true
}

func (r Region) activeContainerPath() []containerStep {
	if len(r.containerPath) == 0 {
		return nil
	}
	rec, ok := r.Selected()
	if !ok {
		return nil
	}
	if !r.containerRoot.IsZero() && rec.Ref() != r.containerRoot {
		return nil
	}
	return r.containerPath
}

func stepContainerKind(root Record, steps []containerStep) string {
	last := steps[len(steps)-1]
	val, _ := valueAtContainerPath(root.Raw(), steps)
	if kind := containerKindForValue(val, last.Field); kind != "" {
		return kind
	}
	return "object"
}

func containerKindForValue(val any, field Field) string {
	switch val.(type) {
	case []any, []string, []Map:
		return "list"
	case Map:
		return "object"
	}
	return field.ContainerKind()
}

func projectContainerRecord(root Record, steps []containerStep) Record {
	last := steps[len(steps)-1]
	resolved := ResolveItemField(last.Field, root.Schema(), root.reader)
	val, _ := valueAtContainerPath(root.Raw(), steps)
	writer := containerWriter{root: root, steps: slices.Clone(steps)}
	if containerKindForValue(val, resolved) == "list" {
		return projectListRecord(root, last, resolved, val, writer)
	}
	parentRaw := containerParentMap(root.Raw(), steps)
	return projectObjectRecord(root, last, resolved, val, parentRaw, writer)
}

func projectListRecord(root Record, step containerStep, resolved Field, val any, writer RecordWriter) Record {
	items, _ := toAnySlice(val)
	fields := make([]Field, 0, len(items))
	raw := make(Map, len(items))
	for i, item := range items {
		key := strconv.Itoa(i)
		raw[key] = item
		elem := Field{
			Name:  key,
			Label: fmt.Sprintf("[%d]", i),
			Value: item,
		}
		switch item.(type) {
		case Map:
			elem.Kind = FieldObject
		case []any, []string, []Map:
			elem.Kind = FieldList
		default:
			if resolved.ItemKind != "" {
				elem.Kind = resolved.ItemKind
			} else if len(resolved.ItemFields) > 0 || len(resolved.Variants) > 0 {
				elem.Kind = FieldObject
			} else {
				elem.Kind = inferFieldKind(item)
			}
		}
		if elem.Kind == FieldObject {
			elem.ItemFields = slices.Clone(resolved.ItemFields)
			elem.ItemSchemaRef = resolved.ItemSchemaRef
			elem.Variants = cloneVariants(resolved.Variants)
			elem.KeyChoices = slices.Clone(resolved.KeyChoices)
			elem.KeyChoicesFrom = resolved.KeyChoicesFrom
		} else if elem.Kind == FieldList {
			elem.ItemSchemaRef = resolved.ItemSchemaRef
		} else {
			elem.RefKind = resolved.RefKind
			elem.Choices = slices.Clone(resolved.Choices)
		}
		elem = elem.WithPresentation(Map{"section": "Items"})
		fields = append(fields, elem)
	}
	schema := Schema{
		Kind:   root.Kind(),
		Title:  step.Label,
		Fields: fields,
		Defs:   root.Schema().Defs,
	}
	return NewRecord(root.Ref(), schema, raw, root.reader, writer)
}

func projectObjectRecord(root Record, step containerStep, resolved Field, val any, parentRaw Map, writer RecordWriter) Record {
	objMap := toMapValue(val)
	var declared []Field
	if len(resolved.Variants) > 0 {
		if _, vFields, ok := MatchVariant(resolved.Variants, objMap); ok {
			declared = vFields
		}
	}
	if len(declared) == 0 && len(resolved.ItemFields) > 0 {
		declared = slices.Clone(resolved.ItemFields)
	}
	if resolved.KeyChoicesFrom != "" && len(objMap) > 0 {
		paramFields := resolveParamFields(resolved, parentRaw, root.reader)
		if len(paramFields) > 0 {
			seen := make(map[string]bool, len(declared))
			for _, f := range declared {
				seen[f.Name] = true
			}
			extraKeys := make([]string, 0, len(objMap))
			for k := range objMap {
				if !seen[k] {
					if _, ok := paramFields[k]; ok {
						extraKeys = append(extraKeys, k)
					}
				}
			}
			sort.Strings(extraKeys)
			for _, k := range extraKeys {
				declared = append(declared, paramFields[k])
			}
		}
	}
	if resolved.ItemKind != "" {
		var extras []string
		for key := range objMap {
			if !slices.ContainsFunc(declared, func(field Field) bool { return field.Name == key }) {
				extras = append(extras, key)
			}
		}
		slices.Sort(extras)
		for _, key := range extras {
			declared = append(declared, Field{Name: key, Label: key, Kind: resolved.ItemKind})
		}
	}
	schema := Schema{
		Kind:   root.Kind(),
		Title:  step.Label,
		Fields: declared,
		Defs:   root.Schema().Defs,
	}
	return NewRecord(root.Ref(), schema, objMap, root.reader, writer)
}

type containerWriter struct {
	root  Record
	steps []containerStep
}

func (w containerWriter) Patch(_ Ref, patch Map) (SaveResult, error) {
	return patchContainer(w.root, w.steps, func(cur any, stepField Field) (any, error) {
		if containerKindForValue(cur, stepField) == "list" {
			items, wasStrings := toAnySlice(cur)
			for k, v := range patch {
				idx, err := strconv.Atoi(k)
				if err != nil || idx < 0 || idx >= len(items) {
					return nil, fmt.Errorf("invalid list index %q", k)
				}
				items[idx] = v
			}
			return restoreSliceType(items, wasStrings), nil
		}
		m := toMapValue(cur)
		for k, v := range patch {
			m[k] = v
		}
		return m, nil
	})
}

func (w containerWriter) Relate(kind string, _, to Ref) (SaveResult, error) {
	return w.root.Relate(kind, to)
}

func (w containerWriter) Unrelate(kind string, _, to Ref) (SaveResult, error) {
	return w.root.Unrelate(kind, to)
}

func (w containerWriter) Archive(_ Ref) (SaveResult, error) { return w.root.Archive() }
func (w containerWriter) Restore(_ Ref) (SaveResult, error) { return w.root.Restore() }

func patchContainer(root Record, steps []containerStep, mutate func(cur any, leafField Field) (any, error)) (SaveResult, error) {
	if len(steps) == 0 {
		return SaveResult{}, fmt.Errorf("empty container path")
	}
	topKey := steps[0].Key
	rootVal := deepCopyValue(root.Raw()[topKey])
	updated, err := updateContainerAt(rootVal, steps[0].Field, steps[1:], mutate)
	if err != nil {
		return SaveResult{}, err
	}
	return root.Set(topKey, updated)
}

func valueAtContainerPath(rootRaw Map, steps []containerStep) (any, bool) {
	if len(steps) == 0 {
		return rootRaw, true
	}
	cur, ok := rootRaw[steps[0].Key]
	if !ok {
		return nil, false
	}
	for i := 1; i < len(steps); i++ {
		step := steps[i]
		prevField := steps[i-1].Field
		if containerKindForValue(cur, prevField) == "list" {
			items, _ := toAnySlice(cur)
			idx, err := strconv.Atoi(step.Key)
			if err != nil || idx < 0 || idx >= len(items) {
				return nil, false
			}
			cur = items[idx]
		} else {
			m, ok := cur.(Map)
			if !ok {
				return nil, false
			}
			val, exists := m[step.Key]
			if !exists {
				return nil, false
			}
			cur = val
		}
	}
	return cur, true
}

func containerParentMap(rootRaw Map, steps []containerStep) Map {
	if len(steps) <= 1 {
		return rootRaw
	}
	val, ok := valueAtContainerPath(rootRaw, steps[:len(steps)-1])
	if !ok {
		return nil
	}
	m, _ := val.(Map)
	return m
}

func updateContainerAt(cur any, curField Field, remaining []containerStep, mutate func(any, Field) (any, error)) (any, error) {
	if len(remaining) == 0 {
		return mutate(cur, curField)
	}
	next := remaining[0]
	if containerKindForValue(cur, curField) == "list" {
		items, wasStrings := toAnySlice(cur)
		idx, err := strconv.Atoi(next.Key)
		if err != nil || idx < 0 || idx >= len(items) {
			return nil, fmt.Errorf("list index %q out of range", next.Key)
		}
		updatedChild, err := updateContainerAt(items[idx], next.Field, remaining[1:], mutate)
		if err != nil {
			return nil, err
		}
		items[idx] = updatedChild
		return restoreSliceType(items, wasStrings), nil
	}
	m := toMapValue(cur)
	updatedChild, err := updateContainerAt(m[next.Key], next.Field, remaining[1:], mutate)
	if err != nil {
		return nil, err
	}
	m[next.Key] = updatedChild
	return m, nil
}

func toAnySlice(val any) ([]any, bool) {
	switch v := val.(type) {
	case []any:
		return slices.Clone(v), false
	case []string:
		out := make([]any, len(v))
		for i, s := range v {
			out[i] = s
		}
		return out, true
	case []Map:
		out := make([]any, len(v))
		for i, m := range v {
			out[i] = CopyJSONMap(m)
		}
		return out, false
	default:
		return []any{}, false
	}
}

func restoreSliceType(items []any, preferStrings bool) any {
	if !preferStrings {
		return items
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return items
		}
		out[i] = s
	}
	return out
}

func toMapValue(val any) Map {
	if m, ok := val.(Map); ok && m != nil {
		return CopyJSONMap(m)
	}
	return Map{}
}

func deepCopyValue(value any) any {
	switch v := value.(type) {
	case []Map:
		out := make([]Map, len(v))
		for i, m := range v {
			out[i] = CopyJSONMap(m)
		}
		return out
	default:
		return copyJSONValue(value)
	}
}

func (r Region) containerCapabilities(rootRec, activeRec Record, fields []Field, focused Field, hasFocus bool) []Capability {
	steps := r.activeContainerPath()
	inContainer := len(steps) > 0
	var caps []Capability

	if hasFocus && focused.IsContainer() {
		caps = append(caps, Capability{
			Name:  "property.enter",
			Hint:  "enter " + focused.Name,
			Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return r.enterContainer(rs, rootRec, focused)
			},
		})
	}
	if inContainer {
		caps = append(caps,
			Capability{
				Name:  "property.back",
				Hint:  "parent container",
				Owner: r.Ref(),
				Apply: r.exitContainer,
			},
			Capability{
				Name:  "property.add",
				Hint:  "add item",
				Owner: r.Ref(),
				Apply: func(rs RunState, args Args) RunState {
					return r.addContainerEntry(rs, rootRec, steps, focused, hasFocus, args)
				},
			},
		)
		if hasFocus {
			caps = append(caps, Capability{
				Name:  "property.remove",
				Hint:  "remove item",
				Owner: r.Ref(),
				Apply: func(rs RunState, _ Args) RunState {
					return r.removeContainerEntry(rs, rootRec, steps, focused)
				},
			})
		}
		if stepContainerKind(rootRec, steps) == "list" && hasFocus {
			if idx, ok := listFieldIndex(focused); ok {
				listVal, _ := valueAtContainerPath(rootRec.Raw(), steps)
				items, _ := toAnySlice(listVal)
				caps = append(caps, Capability{
					Name:  "property.duplicate",
					Hint:  "duplicate item",
					Owner: r.Ref(),
					Apply: func(rs RunState, _ Args) RunState {
						return r.duplicateListEntry(rs, rootRec, steps, idx)
					},
				})
				if idx > 0 {
					caps = append(caps, Capability{
						Name:  "property.moveUp",
						Hint:  "move item up",
						Owner: r.Ref(),
						Apply: func(rs RunState, _ Args) RunState {
							return r.moveListEntry(rs, rootRec, steps, idx, idx-1)
						},
					})
				}
				if idx >= 0 && idx < len(items)-1 {
					caps = append(caps, Capability{
						Name:  "property.moveDown",
						Hint:  "move item down",
						Owner: r.Ref(),
						Apply: func(rs RunState, _ Args) RunState {
							return r.moveListEntry(rs, rootRec, steps, idx, idx+1)
						},
					})
				}
			}
		}
	}
	if hasFocus || inContainer {
		caps = append(caps, Capability{
			Name:  "property.editRaw",
			Hint:  "edit raw JSON",
			Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return r.editRawProperty(rs, rootRec, activeRec, steps, focused, hasFocus)
			},
		})
	}
	return caps
}

func listFieldIndex(f Field) (int, bool) {
	idx, err := strconv.Atoi(f.Name)
	return idx, err == nil && idx >= 0
}

func (r Region) enterContainer(rs RunState, rootRec Record, focused Field) RunState {
	steps := r.activeContainerPath()
	label := focused.Name
	if len(steps) > 0 && stepContainerKind(rootRec, steps) == "list" {
		label = fmt.Sprintf("[%s]", focused.Name)
	}
	resolved := ResolveItemField(focused, rootRec.Schema(), rootRec.reader)
	step := containerStep{
		Key:    focused.Name,
		Label:  label,
		Field:  resolved,
		Cursor: r.formField,
	}
	nextSteps := append(slices.Clone(steps), step)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
		cur.containerPath = nextSteps
		cur.containerRoot = rootRec.Ref()
		cur.formField = 0
		return cur.CloseInput()
	}))
}

func (r Region) exitContainer(rs RunState, _ Args) RunState {
	steps := r.activeContainerPath()
	if len(steps) == 0 {
		return rs
	}
	last := steps[len(steps)-1]
	remaining := slices.Clone(steps[:len(steps)-1])
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
		cur.containerPath = remaining
		if len(remaining) == 0 {
			cur.containerRoot = Ref{}
		}
		cur.formField = last.Cursor
		return cur.CloseInput()
	}))
}

func (r Region) addContainerEntry(rs RunState, rootRec Record, steps []containerStep, focused Field, hasFocus bool, args Args) RunState {
	last := steps[len(steps)-1]
	resolved := ResolveItemField(last.Field, rootRec.Schema(), rootRec.reader)
	kind := stepContainerKind(rootRec, steps)
	pickerView := args.String("picker", args.String("choicePicker", "modal.picker"))

	if kind == "list" {
		insertIdx := 0
		if hasFocus {
			if idx, ok := listFieldIndex(focused); ok {
				insertIdx = idx + 1
			}
		}
		if len(resolved.Variants) > 0 {
			if chosen := args.String("variant", ""); chosen != "" {
				if vFields, ok := resolved.Variants[chosen]; ok {
					return r.insertListValue(rs, rootRec, steps, insertIdx, DefaultObjectForVariant(chosen, vFields), false)
				}
			}
			return r.pickListVariant(rs, rootRec, steps, last.Label, resolved.Variants, insertIdx, pickerView)
		}
		if len(resolved.ItemFields) > 0 {
			return r.insertListValue(rs, rootRec, steps, insertIdx, DefaultObjectForFields(resolved.ItemFields), false)
		}
		if value, given := args["value"]; given {
			return r.insertListValue(rs, rootRec, steps, insertIdx, value, false)
		}
		return r.openAddScalarInput(rs, rootRec, steps, last.Label, resolved, insertIdx)
	}

	// Object/map container.
	curVal, _ := valueAtContainerPath(rootRec.Raw(), steps)
	curMap := toMapValue(curVal)
	parentRaw := containerParentMap(rootRec.Raw(), steps)
	paramFields := resolveParamFields(resolved, parentRaw, rootRec.reader)

	if key := strings.TrimSpace(args.String("key", "")); key != "" {
		val := defaultForObjectKey(key, resolved, paramFields)
		if explicit, given := args["value"]; given {
			val = explicit
		}
		return r.insertObjectKey(rs, rootRec, steps, key, val, false)
	}

	suggestions := ResolveKeyChoices(resolved, parentRaw, rootRec.reader)
	remaining := make([]ChoiceOption, 0, len(suggestions))
	for _, opt := range suggestions {
		if _, exists := curMap[opt.Value]; !exists {
			remaining = append(remaining, opt)
		}
	}
	if len(remaining) > 0 {
		return r.pickObjectKey(rs, rootRec, steps, last.Label, resolved, paramFields, remaining, pickerView)
	}
	return r.openAddKeyInput(rs, rootRec, steps, last.Label, resolved, paramFields)
}

func (r Region) pickListVariant(rs RunState, rootRec Record, steps []containerStep, label string, variants map[string][]Field, insertIdx int, pickerView string) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("variant picker requires a page loader"))
	}
	names := sortedVariantKeys(variants)
	items := make([]Map, 0, len(names))
	for _, name := range names {
		items = append(items, Map{"title": name, "value": name})
	}
	picker, err := loader.Open(Route{View: pickerView, Params: Map{"title": "Add " + label, "items": items}})
	if err != nil {
		return rs.Fail(err)
	}
	picker = picker.UpdateRegion(picker.FocusID(), func(region Region) Region {
		return region.WithSelection(func(state RunState, picked Record) RunState {
			variantName := picked.Field("value").DisplayText()
			newElem := DefaultObjectForVariant(variantName, variants[variantName])
			return r.insertListValue(state, rootRec, steps, insertIdx, newElem, true)
		})
	})
	return rs.WithScreen(rs.Screen().Push(picker))
}

func (r Region) openAddScalarInput(rs RunState, rootRec Record, steps []containerStep, label string, resolved Field, insertIdx int) RunState {
	elemKind := resolved.ItemKind
	if elemKind == "" {
		elemKind = FieldText
	}
	elemField := Field{Name: label, Kind: elemKind, RefKind: resolved.RefKind, Choices: resolved.Choices}
	input := NewTextInput(r.ID()+".container.add", "Add "+label, "", "insert",
		func(state RunState, text string) RunState {
			value, err := elemField.ParseText(text)
			if err != nil {
				return state.Fail(err)
			}
			return r.insertListValue(state, rootRec, steps, insertIdx, value, false)
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

func (r Region) pickObjectKey(rs RunState, rootRec Record, steps []containerStep, label string, resolved Field, paramFields map[string]Field, suggestions []ChoiceOption, pickerView string) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("key picker requires a page loader"))
	}
	items := optionRows(suggestions, nil)
	items = append(items, Map{"title": "+ Custom key...", "custom": true})
	picker, err := loader.Open(Route{View: pickerView, Params: Map{"title": "Add key to " + label, "items": items}})
	if err != nil {
		return rs.Fail(err)
	}
	picker = picker.UpdateRegion(picker.FocusID(), func(region Region) Region {
		return region.WithSelection(func(state RunState, picked Record) RunState {
			if custom, _ := picked.Field("custom").AsBool(); custom {
				popped := state.WithScreen(state.Screen().Pop())
				return r.openAddKeyInput(popped, rootRec, steps, label, resolved, paramFields)
			}
			key := picked.Field("value").DisplayText()
			val := defaultForObjectKey(key, resolved, paramFields)
			return r.insertObjectKey(state, rootRec, steps, key, val, true)
		})
	})
	return rs.WithScreen(rs.Screen().Push(picker))
}

func (r Region) openAddKeyInput(rs RunState, rootRec Record, steps []containerStep, label string, resolved Field, paramFields map[string]Field) RunState {
	input := NewTextInput(r.ID()+".container.addKey", "Add key to "+label, "", "insert",
		func(state RunState, text string) RunState {
			key := strings.TrimSpace(text)
			if key == "" {
				return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
			}
			val := defaultForObjectKey(key, resolved, paramFields)
			return r.insertObjectKey(state, rootRec, steps, key, val, false)
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

func defaultForObjectKey(key string, resolved Field, paramFields map[string]Field) any {
	for _, f := range resolved.ItemFields {
		if f.Name == key {
			return DefaultValueForField(f)
		}
	}
	if pf, ok := paramFields[key]; ok {
		return DefaultValueForField(pf)
	}
	return ""
}

func (r Region) insertListValue(rs RunState, rootRec Record, steps []containerStep, insertIdx int, value any, closePicker bool) RunState {
	if closePicker {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	liveRoot := r.liveRootRecord(rs, rootRec)
	var placed int
	saved, err := patchContainer(liveRoot, steps, func(cur any, _ Field) (any, error) {
		items, wasStrings := toAnySlice(cur)
		pos := min(max(0, insertIdx), len(items))
		items = slices.Insert(items, pos, value)
		placed = pos
		return restoreSliceType(items, wasStrings), nil
	})
	if err != nil {
		return rs.Fail(err)
	}
	return r.applyContainerChange(rs, liveRoot, saved, steps, strconv.Itoa(placed))
}

func (r Region) insertObjectKey(rs RunState, rootRec Record, steps []containerStep, key string, value any, closePicker bool) RunState {
	if closePicker {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	liveRoot := r.liveRootRecord(rs, rootRec)
	saved, err := patchContainer(liveRoot, steps, func(cur any, _ Field) (any, error) {
		m := toMapValue(cur)
		m[key] = value
		return m, nil
	})
	if err != nil {
		return rs.Fail(err)
	}
	return r.applyContainerChange(rs, liveRoot, saved, steps, key)
}

func (r Region) removeContainerEntry(rs RunState, rootRec Record, steps []containerStep, focused Field) RunState {
	liveRoot := r.liveRootRecord(rs, rootRec)
	kind := stepContainerKind(liveRoot, steps)
	saved, err := patchContainer(liveRoot, steps, func(cur any, _ Field) (any, error) {
		if kind == "list" {
			items, wasStrings := toAnySlice(cur)
			idx, err := strconv.Atoi(focused.Name)
			if err != nil || idx < 0 || idx >= len(items) {
				return nil, fmt.Errorf("invalid list index %q", focused.Name)
			}
			items = slices.Delete(items, idx, idx+1)
			return restoreSliceType(items, wasStrings), nil
		}
		m := toMapValue(cur)
		delete(m, focused.Name)
		return m, nil
	})
	if err != nil {
		return rs.Fail(err)
	}
	return r.applyContainerChange(rs, liveRoot, saved, steps, "")
}

func (r Region) duplicateListEntry(rs RunState, rootRec Record, steps []containerStep, idx int) RunState {
	liveRoot := r.liveRootRecord(rs, rootRec)
	saved, err := patchContainer(liveRoot, steps, func(cur any, _ Field) (any, error) {
		items, wasStrings := toAnySlice(cur)
		if idx < 0 || idx >= len(items) {
			return nil, fmt.Errorf("invalid list index %d", idx)
		}
		cloned := deepCopyValue(items[idx])
		items = slices.Insert(items, idx+1, cloned)
		return restoreSliceType(items, wasStrings), nil
	})
	if err != nil {
		return rs.Fail(err)
	}
	return r.applyContainerChange(rs, liveRoot, saved, steps, strconv.Itoa(idx+1))
}

func (r Region) moveListEntry(rs RunState, rootRec Record, steps []containerStep, from, to int) RunState {
	liveRoot := r.liveRootRecord(rs, rootRec)
	saved, err := patchContainer(liveRoot, steps, func(cur any, _ Field) (any, error) {
		items, wasStrings := toAnySlice(cur)
		if from < 0 || from >= len(items) || to < 0 || to >= len(items) {
			return nil, fmt.Errorf("move indices out of range: %d -> %d", from, to)
		}
		items[from], items[to] = items[to], items[from]
		return restoreSliceType(items, wasStrings), nil
	})
	if err != nil {
		return rs.Fail(err)
	}
	return r.applyContainerChange(rs, liveRoot, saved, steps, strconv.Itoa(to))
}

func (r Region) editRawProperty(rs RunState, rootRec, activeRec Record, steps []containerStep, focused Field, hasFocus bool) RunState {
	var rawVal any
	label := activeRec.HumanTitle()
	if hasFocus {
		label = focused.Name
		rawVal = activeRec.Raw()[focused.Name]
		if rawVal == nil {
			switch focused.ContainerKind() {
			case "list":
				rawVal = []any{}
			case "object":
				rawVal = Map{}
			}
		}
	} else if len(steps) > 0 {
		label = steps[len(steps)-1].Label
		rawVal, _ = valueAtContainerPath(rootRec.Raw(), steps)
		if rawVal == nil {
			if stepContainerKind(rootRec, steps) == "list" {
				rawVal = []any{}
			} else {
				rawVal = Map{}
			}
		}
	}
	encoded, err := json.Marshal(rawVal)
	if err != nil {
		return rs.Fail(err)
	}
	input := NewTextInput(r.ID()+".property.raw", label+" (JSON)", string(encoded), "insert",
		func(state RunState, text string) RunState {
			var parsed any
			if err := json.Unmarshal([]byte(text), &parsed); err != nil {
				return state.Fail(fmt.Errorf("invalid JSON: %w", err))
			}
			liveRoot := r.liveRootRecord(state, rootRec)
			if hasFocus {
				target := liveRoot
				if len(steps) > 0 {
					target = projectContainerRecord(liveRoot, steps)
				}
				saved, err := target.Set(focused.Name, parsed)
				if err != nil {
					return state.Fail(err)
				}
				return r.applyContainerChange(state, liveRoot, saved, steps, focused.Name)
			}
			saved, err := patchContainer(liveRoot, steps, func(_ any, _ Field) (any, error) {
				return parsed, nil
			})
			if err != nil {
				return state.Fail(err)
			}
			return r.applyContainerChange(state, liveRoot, saved, steps, "")
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

func (r Region) liveRootRecord(rs RunState, fallback Record) Record {
	if reg, ok := rs.Screen().Top().Page().RegionByID(r.ID()); ok {
		if rec, ok := reg.Selected(); ok {
			return rec
		}
	}
	return fallback
}

func (r Region) applyContainerChange(rs RunState, rootRec Record, saved SaveResult, steps []containerStep, focusFieldName string) RunState {
	rs = rootRec.applyRecordChange(rs, saved, nil)
	updatedRoot := saved.Record()
	var updatedFields []Field
	if len(steps) > 0 {
		updatedFields = r.containerFields(projectContainerRecord(updatedRoot, steps))
	} else {
		updatedFields = r.containerFields(updatedRoot)
	}
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
		if focusFieldName != "" {
			for i, f := range updatedFields {
				if f.Name == focusFieldName {
					cur.formField = i
					return cur.CloseInput()
				}
			}
		}
		if len(updatedFields) == 0 {
			cur.formField = 0
		} else if cur.formField >= len(updatedFields) {
			cur.formField = len(updatedFields) - 1
		}
		return cur.CloseInput()
	}))
}
