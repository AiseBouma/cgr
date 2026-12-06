package ast

import "reflect"

// Rewrite walks the syntax tree under x and replaces an expression for which fe returns something other than nil, and a
// statement for which fs does (in fields and slices of type Expr and Stmt). It does not go into what it put in, nor
// into the declarations and types that the checker hangs on the tree (FuncDecl, Var, ConstDecl, TypeRef, types).
func Rewrite(x any, fe func(Expr) Expr, fs func(Stmt) Stmt) {
	exprT := reflect.TypeOf((*Expr)(nil)).Elem()
	stmtT := reflect.TypeOf((*Stmt)(nil)).Elem()
	var walk func(v reflect.Value)
	replace := func(v reflect.Value) bool { // v: a settable Expr or Stmt
		if v.IsNil() {
			return true
		}
		switch v.Type() {
		case exprT:
			if r := fe(v.Interface().(Expr)); r != nil {
				v.Set(reflect.ValueOf(r))
				return true
			}
		case stmtT:
			if r := fs(v.Interface().(Stmt)); r != nil {
				v.Set(reflect.ValueOf(r))
				return true
			}
		}
		return false
	}
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			if v.IsNil() {
				return
			}
			if (v.Type() == exprT || v.Type() == stmtT) && v.CanSet() && replace(v) {
				return
			}
			walk(v.Elem())
		case reflect.Pointer:
			if v.IsNil() || v.Elem().Kind() != reflect.Struct || skipNode(v.Type().Elem()) {
				return
			}
			walk(v.Elem())
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		}
	}
	walk(reflect.ValueOf(x))
}

func skipNode(t reflect.Type) bool {
	if t.PkgPath() != reflect.TypeOf(Var{}).PkgPath() {
		return true // types.Type, types.StructInfo, ...
	}
	switch t.Name() {
	case "FuncDecl", "Var", "ConstDecl", "TypeRef", "Module", "File", "StructDecl", "InterfaceDecl":
		return true
	}
	return false
}

// ExprHolder holds an expression, to rewrite it (and to replace the expression itself) with Rewrite.
type ExprHolder struct{ E Expr }
