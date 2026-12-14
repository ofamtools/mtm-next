package ui

import "ofam.dev/mtm-next/subsystems/values"

func (r *ViewRegistry) registerTableViews() {
	for _, key := range []string{"table", "dir.list"} {
		r.Register(AdapterFunc{
			Name: key,
			Fn:   r.buildTable,
			CollectionInputs: func(in values.ViewInput) any {
				return tableInputs(in)
			},
		})
	}
}
