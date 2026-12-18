package mtmnext_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrictEncapsulationBoundaries(t *testing.T) {
	t.Parallel()
	dirs := []string{
		"subsystems/todo",
		"subsystems/promptfeed",
		"subsystems/steps",
		"subsystems/checklists",
	}
	if info, err := os.Stat("subsystems/webproto"); err == nil && info.IsDir() {
		dirs = append(dirs, "subsystems/webproto")
	}

	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			violations := checkPackageEncapsulation(t, dir)
			for _, v := range violations {
				t.Error(v)
			}
		})
	}
}

func TestStrictEncapsulationBoundariesDetectsViolations(t *testing.T) {
	t.Parallel()
	src := `package sample

type GoodSpec struct {
	Title string
}

func (g GoodSpec) Label() string { return g.Title }

type BadEntity struct {
	Exported int
	secret   int
}

func (b BadEntity) Value() int { return b.secret }

type Sibling struct {
	entity *BadEntity
}

func (s Sibling) Peek(other BadEntity) int {
	other.secret = 1
	return s.entity.secret + other.secret
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	violations := inspectFilesEncapsulation(fset, []*ast.File{file})
	var sawExported, sawRead, sawWrite bool
	for _, v := range violations {
		if strings.Contains(v, "BadEntity") && strings.Contains(v, "Exported") {
			sawExported = true
		}
		if strings.Contains(v, "Sibling.Peek") && strings.Contains(v, "BadEntity.secret") {
			if strings.Contains(v, ":21:") {
				sawWrite = true
			}
			if strings.Contains(v, ":22:") {
				sawRead = true
			}
		}
		if strings.Contains(v, "GoodSpec") {
			t.Errorf("unexpected violation for transfer struct GoodSpec: %s", v)
		}
	}
	if !sawExported || !sawRead || !sawWrite {
		t.Fatalf("expected exported field + cross-type read & write violations, got: %v", violations)
	}
}

func checkPackageEncapsulation(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", filepath.Join(dir, name), err)
		}
		files = append(files, file)
	}
	return inspectFilesEncapsulation(fset, files)
}

type pkgIndex struct {
	structs       map[string]*ast.StructType
	structFields  map[string]map[string]string // structName -> fieldName -> baseTypeName
	sliceElemType map[string]string            // namedSliceType -> elemTypeName
	hasMethods    map[string]bool
	funcReturns   map[string][]string // funcName -> return type names
	methodReturns map[string][]string // Type.Method -> return type names
}

func inspectFilesEncapsulation(fset *token.FileSet, files []*ast.File) []string {
	idx := &pkgIndex{
		structs:       map[string]*ast.StructType{},
		structFields:  map[string]map[string]string{},
		sliceElemType: map[string]string{},
		hasMethods:    map[string]bool{},
		funcReturns:   map[string][]string{},
		methodReturns: map[string][]string{},
	}

	// Pass 1: collect type declarations and function/method signatures.
	for _, file := range files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					switch underlying := ts.Type.(type) {
					case *ast.StructType:
						idx.structs[ts.Name.Name] = underlying
						fields := map[string]string{}
						if underlying.Fields != nil {
							for _, f := range underlying.Fields.List {
								fieldType := exprTypeName(f.Type)
								if len(f.Names) == 0 {
									if fieldType != "" {
										fields[fieldType] = fieldType
									}
									continue
								}
								for _, name := range f.Names {
									fields[name.Name] = fieldType
								}
							}
						}
						idx.structFields[ts.Name.Name] = fields
					case *ast.ArrayType:
						if elem := exprTypeName(underlying.Elt); elem != "" {
							idx.sliceElemType[ts.Name.Name] = elem
						}
					}
				}
			case *ast.FuncDecl:
				rets := resultTypeNames(d.Type.Results)
				if d.Recv == nil || len(d.Recv.List) == 0 {
					idx.funcReturns[d.Name.Name] = rets
					continue
				}
				recvType := exprTypeName(d.Recv.List[0].Type)
				if recvType != "" {
					idx.hasMethods[recvType] = true
					idx.methodReturns[recvType+"."+d.Name.Name] = rets
				}
			}
		}
	}

	var violations []string

	// Check 1: zero exported fields on stateful structs (structs with methods other than *Spec/*Input/*Patch).
	for name, st := range idx.structs {
		if !idx.hasMethods[name] || isTransferStructName(name) {
			continue
		}
		if st.Fields == nil {
			continue
		}
		for _, f := range st.Fields.List {
			if len(f.Names) == 0 {
				embedded := exprTypeName(f.Type)
				if ast.IsExported(embedded) {
					violations = append(violations, fmt.Sprintf("%s: stateful struct %s embeds exported field %s", fset.Position(f.Pos()), name, embedded))
				}
				continue
			}
			for _, fieldName := range f.Names {
				if fieldName.IsExported() {
					violations = append(violations, fmt.Sprintf("%s: stateful struct %s exports field %s", fset.Position(fieldName.Pos()), name, fieldName.Name))
				}
			}
		}
	}

	// Check 2: zero cross-type unexported field access inside methods.
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv == nil || len(fn.Recv.List) == 0 {
				continue
			}
			recvType := exprTypeName(fn.Recv.List[0].Type)
			if _, isStruct := idx.structs[recvType]; !isStruct {
				continue
			}
			scope := map[string]string{}
			for _, f := range fn.Recv.List {
				for _, n := range f.Names {
					scope[n.Name] = recvType
				}
			}
			bindFieldList(scope, fn.Type.Params)
			bindFieldList(scope, fn.Type.Results)
			idx.inspectBlock(fset, recvType, fn.Name.Name, fn.Body, scope, &violations)
		}
	}

	return violations
}

func (idx *pkgIndex) inspectBlock(fset *token.FileSet, recvType, methodName string, block *ast.BlockStmt, parentScope map[string]string, violations *[]string) {
	if block == nil {
		return
	}
	scope := cloneScope(parentScope)
	for _, stmt := range block.List {
		idx.inspectStmt(fset, recvType, methodName, stmt, scope, violations)
	}
}

func (idx *pkgIndex) inspectStmt(fset *token.FileSet, recvType, methodName string, stmt ast.Stmt, scope map[string]string, violations *[]string) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		idx.inspectBlock(fset, recvType, methodName, s, scope, violations)
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			for _, sp := range gd.Specs {
				if vs, ok := sp.(*ast.ValueSpec); ok {
					declared := exprTypeName(vs.Type)
					for i, name := range vs.Names {
						if declared != "" {
							scope[name.Name] = declared
						} else if i < len(vs.Values) {
							if inferred := idx.inferExprType(vs.Values[i], scope); inferred != "" {
								scope[name.Name] = inferred
							}
						}
					}
					for _, val := range vs.Values {
						idx.inspectExpr(fset, recvType, methodName, val, scope, violations)
					}
				}
			}
		}
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			idx.inspectExpr(fset, recvType, methodName, rhs, scope, violations)
		}
		for _, lhs := range s.Lhs {
			idx.inspectExpr(fset, recvType, methodName, lhs, scope, violations)
		}
		if len(s.Rhs) == 1 && len(s.Lhs) >= 1 {
			types := idx.inferExprTypes(s.Rhs[0], scope)
			for i, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" && i < len(types) && types[i] != "" {
					scope[id.Name] = types[i]
				}
			}
		} else {
			for i, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" && i < len(s.Rhs) {
					if t := idx.inferExprType(s.Rhs[i], scope); t != "" {
						scope[id.Name] = t
					}
				}
			}
		}
	case *ast.IfStmt:
		ifScope := cloneScope(scope)
		idx.inspectStmt(fset, recvType, methodName, s.Init, ifScope, violations)
		idx.inspectExpr(fset, recvType, methodName, s.Cond, ifScope, violations)
		idx.inspectBlock(fset, recvType, methodName, s.Body, ifScope, violations)
		idx.inspectStmt(fset, recvType, methodName, s.Else, ifScope, violations)
	case *ast.ForStmt:
		forScope := cloneScope(scope)
		idx.inspectStmt(fset, recvType, methodName, s.Init, forScope, violations)
		idx.inspectExpr(fset, recvType, methodName, s.Cond, forScope, violations)
		idx.inspectStmt(fset, recvType, methodName, s.Post, forScope, violations)
		idx.inspectBlock(fset, recvType, methodName, s.Body, forScope, violations)
	case *ast.RangeStmt:
		rangeScope := cloneScope(scope)
		idx.inspectExpr(fset, recvType, methodName, s.X, rangeScope, violations)
		if valID, ok := s.Value.(*ast.Ident); ok && valID.Name != "_" {
			if elem := idx.inferElemType(s.X, rangeScope); elem != "" {
				rangeScope[valID.Name] = elem
			}
		}
		idx.inspectBlock(fset, recvType, methodName, s.Body, rangeScope, violations)
	case *ast.SwitchStmt:
		swScope := cloneScope(scope)
		idx.inspectStmt(fset, recvType, methodName, s.Init, swScope, violations)
		idx.inspectExpr(fset, recvType, methodName, s.Tag, swScope, violations)
		idx.inspectBlock(fset, recvType, methodName, s.Body, swScope, violations)
	case *ast.TypeSwitchStmt:
		swScope := cloneScope(scope)
		idx.inspectStmt(fset, recvType, methodName, s.Init, swScope, violations)
		idx.inspectStmt(fset, recvType, methodName, s.Assign, swScope, violations)
		idx.inspectBlock(fset, recvType, methodName, s.Body, swScope, violations)
	case *ast.CaseClause:
		caseScope := cloneScope(scope)
		for _, expr := range s.List {
			idx.inspectExpr(fset, recvType, methodName, expr, caseScope, violations)
		}
		for _, bodyStmt := range s.Body {
			idx.inspectStmt(fset, recvType, methodName, bodyStmt, caseScope, violations)
		}
	case *ast.ReturnStmt:
		for _, res := range s.Results {
			idx.inspectExpr(fset, recvType, methodName, res, scope, violations)
		}
	case *ast.ExprStmt:
		idx.inspectExpr(fset, recvType, methodName, s.X, scope, violations)
	case *ast.DeferStmt:
		idx.inspectExpr(fset, recvType, methodName, s.Call, scope, violations)
	case *ast.GoStmt:
		idx.inspectExpr(fset, recvType, methodName, s.Call, scope, violations)
	case *ast.IncDecStmt:
		idx.inspectExpr(fset, recvType, methodName, s.X, scope, violations)
	case *ast.SendStmt:
		idx.inspectExpr(fset, recvType, methodName, s.Chan, scope, violations)
		idx.inspectExpr(fset, recvType, methodName, s.Value, scope, violations)
	case *ast.LabeledStmt:
		idx.inspectStmt(fset, recvType, methodName, s.Stmt, scope, violations)
	}
}

func (idx *pkgIndex) inspectExpr(fset *token.FileSet, recvType, methodName string, expr ast.Expr, scope map[string]string, violations *[]string) {
	if expr == nil {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncLit:
			litScope := cloneScope(scope)
			bindFieldList(litScope, node.Type.Params)
			bindFieldList(litScope, node.Type.Results)
			idx.inspectBlock(fset, recvType, methodName, node.Body, litScope, violations)
			return false
		case *ast.SelectorExpr:
			targetType := idx.inferExprType(node.X, scope)
			sel := node.Sel.Name
			if targetType != "" && targetType != recvType && !ast.IsExported(sel) {
				if fields, ok := idx.structFields[targetType]; ok {
					if _, isField := fields[sel]; isField {
						*violations = append(*violations, fmt.Sprintf(
							"%s: method %s.%s accesses unexported field %s.%s directly; use a method instead",
							fset.Position(node.Sel.Pos()), recvType, methodName, targetType, sel,
						))
					}
				}
			}
		}
		return true
	})
}

func (idx *pkgIndex) inferExprTypes(expr ast.Expr, scope map[string]string) []string {
	if call, ok := expr.(*ast.CallExpr); ok {
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			if rets, ok := idx.funcReturns[fun.Name]; ok {
				return rets
			}
		case *ast.SelectorExpr:
			if target := idx.inferExprType(fun.X, scope); target != "" {
				if rets, ok := idx.methodReturns[target+"."+fun.Sel.Name]; ok {
					return rets
				}
			}
		}
		return nil
	}
	if single := idx.inferExprType(expr, scope); single != "" {
		return []string{single}
	}
	return nil
}

func (idx *pkgIndex) inferExprType(expr ast.Expr, scope map[string]string) string {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return idx.inferExprType(e.X, scope)
	case *ast.UnaryExpr:
		return idx.inferExprType(e.X, scope)
	case *ast.StarExpr:
		return idx.inferExprType(e.X, scope)
	case *ast.Ident:
		return scope[e.Name]
	case *ast.CompositeLit:
		return exprTypeName(e.Type)
	case *ast.TypeAssertExpr:
		return exprTypeName(e.Type)
	case *ast.IndexExpr:
		return idx.inferElemType(e.X, scope)
	case *ast.SelectorExpr:
		base := idx.inferExprType(e.X, scope)
		if base == "" {
			return ""
		}
		if fields, ok := idx.structFields[base]; ok {
			return fields[e.Sel.Name]
		}
	case *ast.CallExpr:
		if rets := idx.inferExprTypes(e, scope); len(rets) > 0 {
			return rets[0]
		}
	}
	return ""
}

func (idx *pkgIndex) inferElemType(expr ast.Expr, scope map[string]string) string {
	t := idx.inferExprType(expr, scope)
	if elem, ok := idx.sliceElemType[t]; ok {
		return elem
	}
	return strings.TrimPrefix(t, "[]")
}

func isTransferStructName(name string) bool {
	return strings.HasSuffix(name, "Spec") || strings.HasSuffix(name, "Input") || strings.HasSuffix(name, "Patch")
}

func bindFieldList(scope map[string]string, list *ast.FieldList) {
	if list == nil {
		return
	}
	for _, f := range list.List {
		t := exprTypeName(f.Type)
		if t == "" {
			continue
		}
		for _, n := range f.Names {
			scope[n.Name] = t
		}
	}
}

func resultTypeNames(list *ast.FieldList) []string {
	if list == nil {
		return nil
	}
	var out []string
	for _, f := range list.List {
		t := exprTypeName(f.Type)
		count := max(len(f.Names), 1)
		for range count {
			out = append(out, t)
		}
	}
	return out
}

func exprTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return exprTypeName(t.X)
	case *ast.ArrayType:
		if elem := exprTypeName(t.Elt); elem != "" {
			return "[]" + elem
		}
	}
	return ""
}

func cloneScope(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
