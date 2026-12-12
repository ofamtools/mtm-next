package clipboard

type engine struct{ host Host }

func (e *engine) copy(v Value) (bool, error) {
	if e.host == nil {
		return false, nil
	}
	return true, e.host.Copy(v.Text())
}

func (e *engine) read(last Value) (Value, error) {
	if e.host == nil {
		return last, nil
	}
	text, err := e.host.Read()
	if err != nil || text == last.Text() {
		return last, err
	}
	return NewValue(ValueSpec{Text: text, Origin: "system clipboard"}), nil
}
