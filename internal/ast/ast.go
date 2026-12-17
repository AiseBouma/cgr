// Package ast holds the syntax tree. The checker fills in the type and symbol fields.
package ast

import (
	"fmt"
	"sort"
	"strings"

	"cgr/internal/diag"
	"cgr/internal/lang"
	"cgr/internal/lexer"
	"cgr/internal/types"
)

// TypeRef is a type name as written in the source: "int", "byte", "[]byte" or a struct name.
type TypeRef struct {
	Pos  diag.Pos
	Name string
	Args []*TypeRef // type arguments of Option<T> and Result<T, E>, and the element type of []T (Name "[]")
	// Module is M in M.Name (a struct from another module), otherwise empty.
	Module string
	// A function type func(int, string) bool (Name "func"): Args are the parameter types, Ret the result (or nil).
	Ret *TypeRef
	// Resolved: the type itself, for a reference the checker makes (then Name only says what it is).
	Resolved *types.Type
}

// Text is the type reference as it is written: []int, map<string, P>, lib.Point, func(int) bool.
func (tr *TypeRef) Text() string {
	var args []string
	for _, a := range tr.Args {
		args = append(args, a.Text())
	}
	switch tr.Name {
	case "[]":
		return "[]" + args[0]
	case "chan", "link":
		return tr.Name + " " + args[0]
	case "func":
		s := "func(" + strings.Join(args, ", ") + ")"
		if tr.Ret != nil {
			s += " " + tr.Ret.Text()
		}
		return s
	}
	s := tr.Name
	if tr.Module != "" {
		s = tr.Module + "." + s
	}
	if len(args) > 0 {
		s += "<" + strings.Join(args, ", ") + ">"
	}
	return s
}

// Constraint is the constraint of a type parameter, `T: Ordered` or `T: int | float | Stringer`: a value of T must be
// one of the terms (a type, an interface, or a built-in constraint such as Ordered). nil: no constraint (any type).
type Constraint struct {
	Pos   diag.Pos
	Terms []*TypeRef
}

// Text is the constraint as it is written: int | float.
func (c *Constraint) Text() string {
	var s []string
	for _, t := range c.Terms {
		s = append(s, t.Text())
	}
	return strings.Join(s, " | ")
}

// TypeParamsText is <T: Ordered, U> (for messages and an editor).
func TypeParamsText(names []string, cons []*Constraint) string {
	var s []string
	for i, n := range names {
		if i < len(cons) && cons[i] != nil {
			n += ": " + cons[i].Text()
		}
		s = append(s, n)
	}
	return "<" + strings.Join(s, ", ") + ">"
}

// Var is a local variable or parameter.
type Var struct {
	Pos   diag.Pos // where it is declared (for an editor)
	Name  string
	Type  *types.Type
	CName string // unique name in the generated C code
	// Assigned: the variable is assigned again (after its declaration). A heap parameter that is never assigned
	// does not need to be registered: the caller keeps the object rooted during the call.
	Assigned bool
	// Const: the variable is a constant; this is its value as a literal (with the type of the constant).
	Const Expr
}

// ---------- Expressions ----------

type Expr interface {
	Position() diag.Pos
	Type() *types.Type
	SetType(*types.Type)
	isExpr()
}

type Base struct {
	Pos diag.Pos
	T   *types.Type
}

func (b *Base) Position() diag.Pos    { return b.Pos }
func (b *Base) Type() *types.Type     { return b.T }
func (b *Base) SetType(t *types.Type) { b.T = t }
func (b *Base) isExpr()               {}

type (
	IntLit struct {
		Base
		Value int64
		// Unsigned: a literal too large for an int (2^63 up to 2^64-1); Value holds its bits. It is a uint.
		Unsigned bool
	}
	CharLit struct {
		Base
		Value rune
	}
	// Conv is []byte(s) or []char(s): converting a string to an array.
	Conv struct {
		Base
		Target *TypeRef
		X      Expr
	}
	FloatLit struct {
		Base
		Value float64
	}
	StringLit struct {
		Base
		Value []byte
		// Fixed: written between backquotes, never translated.
		Fixed bool
		// Data: the string is used as data (compared, a case value, a map key, an argument of the standard library,
		// converted to bytes, ...): it is not translated. Set by the checker.
		Data bool
		// Translate: the call text.literal(TrIndex, s) that replaces the string at run time, because the program has
		// a translation for it (nil: the string stays as it is). Set by the checker.
		Translate *FuncDecl
		TrIndex   int
	}
	BoolLit struct {
		Base
		Value bool
	}
	Ident struct {
		Base
		Name    string
		Var     *Var
		Builtin string    // "None" for the value None (filled in by the checker)
		Lit     Expr      // a constant (or iota): its value as a literal; the code generator uses that
		FuncRef *FuncDecl // a function as a value (f := double)
		// TypeArgs: Tree<int> in Tree<int>.Leaf (a generic enum)
		TypeArgs []*TypeRef
	}
	// Question is the ? operator: `x?` yields the value of a Some/Ok, or returns from the function with None/Err.
	Question struct {
		Base
		X Expr
	}
	Unary struct {
		Base
		Op lexer.Kind
		X  Expr
		// Lowered: the operator is a method call (-a on a bigint.Int is a.neg()); filled in by the checker.
		Lowered Expr
	}
	Binary struct {
		Base
		Op   lexer.Kind
		X, Y Expr
		// Lowered: the operator is a method call (a + b on bigint.Int is a.add(b)); filled in by the checker.
		Lowered Expr
	}

	// Call is a function call, a builtin (len, print, println) or a conversion (int, byte).
	Call struct {
		Base
		Fun     Expr
		Args    []Expr
		Builtin string    // filled in by the checker
		Func    *FuncDecl // filled in by the checker
		// TypeArgs: module.f<T>(...), only for json.decode<T> and json.fromValue<T>.
		TypeArgs []*TypeRef
		// Value: a call through a function value (f(x) with f a variable, field or element). Fun then gives the function;
		// Func is a helper that only serves the analysis (purity: any function of this type may be the one called).
		Value bool
		// Changes: the call changes its first argument (a.sort(), m.set(k, v), ...): at run time that must not be
		// the value of a constant.
		Changes bool
		// Verb: Builtin "#fmt" formats Args[0] with one verb of fmt.printf/sprintf (filled in by the checker). With a
		// width or precision from the arguments (%*d, %.*f: Width or Prec is FmtStar) they are Args[1] and Args[2].
		Verb *FmtVerb
		// ArgIndex: Builtin "#fmtarg" is argument ArgIndex of the enclosing "#fmtargs" (fmt.printf with * or [n]: the
		// arguments are evaluated once, left to right, then formatted in the order the format says).
		ArgIndex int
	}
	Selector struct {
		Base
		X       Expr
		Name    string
		NamePos diag.Pos // the name after the dot (Pos is the dot)
		Field   *types.Field
		Lit     Expr // module.Constant: the value as a literal
		// FuncRef: module.function as a value (without a call).
		FuncRef *FuncDecl
		// Bound: x.method as a value: the checker makes it func(r R) func(...) { return func(...) { return r.method(...) } }(x),
		// which takes the receiver at this moment (as Go does).
		Bound Expr
		// TypeArgs: geo.Tree<int> in geo.Tree<int>.Leaf (a generic enum of another module)
		TypeArgs []*TypeRef
		// Unpack: made for a, b := e (the number of names on the left): e must be a tuple with that many elements
		Unpack int
	}
	Index struct {
		Base
		X, Index Expr
		// For a map: m[k] calls MapAt (with the line for the panic), m[k] = v calls MapSet.
		MapAt, MapSet *FuncDecl
	}

	// Make is make([]T, n): an array with n elements, each with the default value of T; or make(chan T[, n]): a channel
	// with a buffer for n values (Len nil = unbuffered)
	Make struct {
		Base
		Elem *TypeRef
		Len  Expr
	}

	// TupleLit is (a, b, ...): a tuple. The checker fills in Lit, the struct literal of its tuple type, which codegen
	// makes.
	TupleLit struct {
		Base
		Elems []Expr
		Lit   *Composite
	}
	// Composite is Name{field: value, ...}
	Composite struct {
		Base
		Module   string // M in M.Name{...} (a struct from another module), otherwise empty
		TypeName string
		TypeArgs []*TypeRef // Name<T, ...>{...}: a generic struct
		Elems    []*KeyValue
		Struct   *types.StructInfo
		Enum     bool // made by the checker for Shape.Circle(...): the hidden fields of an enum may be set
	}
)

// FuncLit is an anonymous function, `func(x int) int { return x + n }`: a closure. The checker checks its body as a
// function of its own (Decl, with the variables of the functions around it that it uses as Captured: those values are
// copied into the closure object when it is made; a variable that is also assigned is first moved into a cell, see
// check/closures.go).
type FuncLit struct {
	Base
	Params   []*Param
	Result   *TypeRef // nil: no result
	Body     *Block
	Decl     *FuncDecl // the function made from it (filled in by the checker)
	Captured []*Var    // the captured variables, as seen where the literal is (filled in by the checker)
}

// CExpr is a piece of C made by codegen itself (it never comes from the parser or the checker).
type CExpr struct {
	Base
	Code string
}

// ArrayLit is []T{a, b, c}.
type ArrayLit struct {
	Base
	Target *TypeRef // nil if the type is omitted (an element of another literal: {1, 2})
	Elems  []Expr
}

// MapLit is map<K, V>{k: v, ...}.
type MapLit struct {
	Base
	Target     *TypeRef // nil if the type is omitted
	Keys, Vals []Expr
	MapSet     *FuncDecl // filled in by the checker: the set method of the map
}

// SetLit is set<T>{a, b, ...}.
type SetLit struct {
	Base
	Target *TypeRef // nil if the type is omitted
	Elems  []Expr
	SetAdd *FuncDecl // filled in by the checker: the add method of the set
}

// ElidedLit is {...} without a type, as an element of an array or map literal: [][]int{{1, 2}, {3}}, []P{{x: 1}}.
// The checker replaces it with an ArrayLit, MapLit or Composite of the expected type. Keys[i] is nil without a key.
type ElidedLit struct {
	Base
	Keys, Vals []Expr
}

type KeyValue struct {
	Pos   diag.Pos
	Key   string
	Value Expr
	Field *types.Field
}

// ---------- Statements ----------

type Stmt interface {
	Position() diag.Pos
	isStmt()
}

type StmtBase struct{ Pos diag.Pos }

func (s *StmtBase) Position() diag.Pos { return s.Pos }
func (s *StmtBase) isStmt()            {}

type (
	// VarDecl covers both `var x T = e` and `x := e`.
	VarDecl struct {
		StmtBase
		Name string
		Type *TypeRef // may be nil
		Init Expr     // may be nil
		Cap  Expr     // expected size in `var a []T(n)`; may be nil
		Var  *Var
	}
	// MultiAssign is `a, b = e1, e2`: first the right sides (and the indexes on the left), then the assignments from
	// left to right, as in Go (so a, b = b, a swaps). The checker fills Assigns: one Assign per target.
	MultiAssign struct {
		StmtBase
		LHS, RHS []Expr
		Assigns  []*Assign
	}
	// Seq is several statements in the current scope (no block of its own): `x, y := 1, 2` and `var a, b int`.
	Seq struct {
		StmtBase
		Stmts []Stmt
	}
	// Assign is `x = e`; with Op != lexer.EOF it is `x op= e` (also x++ and x--).
	Assign struct {
		StmtBase
		LHS, RHS Expr
		Op       lexer.Kind
	}
	ExprStmt struct {
		StmtBase
		X Expr
	}
	Return struct {
		StmtBase
		X    Expr
		Func *FuncDecl
	}
	Block struct {
		StmtBase
		Stmts []Stmt
	}
	// If: Init and Else may be nil. Else is a *Block or an *If.
	If struct {
		StmtBase
		Init Stmt
		Cond Expr
		Then *Block
		Else Stmt
	}
	// For covers `for {}`, `for cond {}` and `for init; cond; post {}`.
	For struct {
		StmtBase
		Init Stmt
		Cond Expr
		Post Stmt
		Body *Block
	}
	// RangeFor is `for i, c := range x { ... }` (also `for c := range x` and with _). With a single name, that name is in
	// Key; the checker turns it into the value (except for a channel that is Val, with Key = "_"). The checker lowers the
	// loop into an ordinary for loop (Lowered); codegen and the analyses use that.
	RangeFor struct {
		StmtBase
		Key, Val       string // "" = not given, "_" = ignored
		KeyPos, ValPos diag.Pos
		X              Expr
		Body           *Block
		Lowered        *Block
	}
	// RunStmt is `run f(...)`: f runs as a new coroutine; with Worker it is `worker f(...)`: f runs on its own
	// thread with its own heap, and the arguments are copied there.
	RunStmt struct {
		StmtBase
		Call   *Call
		Worker bool
	}
	// RunExpr is `run f(...)` or `worker f(...)` used as a value: a channel (a link for a worker) that receives one
	// Result when f has ended: Ok(its result) (Ok(true) without one), or Err(the message of its panic).
	RunExpr struct {
		Base
		Call   *Call
		Worker bool
	}
	// SelectStmt is `select { case v := <-c: ... case c <- x: ... default: ... }`.
	SelectStmt struct {
		StmtBase
		Clauses []*SelectClause
		Link    bool // the cases are links (filled in by the checker)
		Mixed   bool // channels and links together
	}
	// TypeAssert is x.(T): Option<T> (Some if x is a T). In a type switch the tag is x.(type) (IsType). The checker also
	// uses it internally as a test (Mode 1: is x a T?) and as a conversion (Mode 2: x as T, when that is already known).
	TypeAssert struct {
		Base
		X      Expr
		Target *TypeRef
		IsType bool
		Struct *types.StructInfo // the target type (filled in by the checker)
		Mode   int
	}
	// ConstRef is the value of a constant that is computed when the program starts (ConstDecl.Runtime): it is the
	// Lit of an Ident or Selector that refers to it.
	ConstRef struct {
		Base
		Decl *ConstDecl
	}
	// Slice is a[i..j], a[i..], a[..j] or a[..] on an array or string: a new array or string with a copy of the
	// elements (characters) i up to j (not including j). Lo and Hi are nil when left out (0 and the length).
	Slice struct {
		Base
		X      Expr
		Lo, Hi Expr
	}
	// TypeCase is a type in a case of a type switch (case Box<int>:); the checker reads it as a type, not a value.
	TypeCase struct {
		Base
		Ref *TypeRef
	}
	// ConstStmt is a const declaration inside a function (one constant or a block).
	ConstStmt struct {
		StmtBase
		Decls []*ConstDecl
	}
	// DeferStmt is `defer f(...)`: the call happens when the function returns (the arguments are evaluated now).
	DeferStmt struct {
		StmtBase
		Call *Call
	}
	// Send is `c <- v`.
	Send struct {
		StmtBase
		Chan, Value Expr
	}
	Break    struct{ StmtBase }
	Continue struct{ StmtBase }
	// Switch is both pattern matching on Option/Result (Pattern=true) and an ordinary value switch.
	Switch struct {
		StmtBase
		Init    Stmt
		Tag     Expr
		Clauses []*CaseClause
		Pattern bool // filled in by the checker
		// A type switch: switch [bind :=] x.(type) { case Circle: ... }. The checker lowers it into Lowered.
		TypeBind    string
		TypeBindPos diag.Pos
		Lowered     *Block
		// NoRoot: the subject is a variable or a field of a variable; that is already rooted, so the value does not need
		// another rooted temporary (filled in by the checker).
		NoRoot bool
		// Let: the parser made this switch from a short form that takes the value out of an Option or Result
		// (LetIf: `if x := e {`, LetElse: `x := e else {`, LetFor: the body of `for x := e {`). Its patterns are then
		// ValuePattern(x), NoValuePattern and ErrorPattern(e), which the checker reads as Some/Ok, None/Err(_) and Err(e).
		Let int
	}
	// LetElse is `x := e else { ... }` (also `x := e else err { ... }`) as the parser reads it; it does not reach the
	// checker: the parser turns it and the statements after it into a Switch (see nestLetElse).
	LetElse struct {
		StmtBase
		Name    string
		X       Expr
		ErrName string // "" = no name for the error
		ErrPos  diag.Pos
		Else    *Block
	}
)

// FmtVerb is one verb of a format of fmt.printf and fmt.sprintf: %-8.3f is Verb 'f', Flags FmtMinus, Width 8, Prec 3.
type FmtVerb struct {
	Verb        rune
	Flags       int
	Width, Prec int // -1: not given
}

// FmtStar as the Width or Prec of a FmtVerb: the value comes from an argument (%*d, %.*f).
const FmtStar = -2

// The flags of a FmtVerb (the same numbers as CGR_F_* in the runtime).
const (
	FmtMinus = 1 << iota
	FmtPlus
	FmtSpace
	FmtZero
	FmtSharp
)

// The forms of Switch.Let.
const (
	LetNone = iota
	LetIf
	LetElseForm
	LetFor
	LetCheck  // f() else { ... } (or _ := f() else): no value is bound, so the else block need not leave
	LetAssign // x = e else { ... }: x keeps its value when e has none, so the else block need not leave
	LetReturn // return e else { ... }: returns the value of e; the else block must leave
)

// The pattern names of a Switch made from a short form (they cannot be written in a program).
const (
	ValuePattern   = "$value"
	NoValuePattern = "$none"
	ErrorPattern   = "$error"
)

// CaseClause is one `case ...:` or `default:` of a switch.
type CaseClause struct {
	Pos     diag.Pos
	Exprs   []Expr // patterns (Some(x), None, Ok(v), Err(e)) or values
	Default bool
	Body    []Stmt
	Variant string // "Some", "None", "Ok" or "Err" (filled in by the checker)
	Bind    *Var   // the variable bound by the pattern, or nil
	// Borrowed: the branch cannot release the object of the bound variable (no field assignments, no impure
	// calls, no use after the subject is assigned again), so the bound variable does not need to be rooted separately:
	// it borrows from the subject (filled in by the checker).
	Borrowed bool
}

// SelectClause is one case of a select: a receive (`case <-c`, `case v := <-c`, `case v, ok := <-c`), a
// send (`case c <- x`) or `default`.
type SelectClause struct {
	Pos     diag.Pos
	Default bool
	Send    bool
	Chan    Expr // the channel
	Value   Expr // the value of a send
	// For a receive: the names of the value and of ok ("" = not given, "_" = ignored).
	Bind, Ok       string
	BindPos, OkPos diag.Pos
	Body           []Stmt
	BindVar, OkVar *Var // filled in by the checker
}

// ---------- Declarations ----------

type FieldDecl struct {
	Pos  diag.Pos
	Name string
	Type *TypeRef
}

type StructDecl struct {
	Pos     diag.Pos
	NamePos diag.Pos // the name itself (Pos is "type")
	Private bool     // only usable within its own module
	Name    string
	// TypeParams: a generic struct `type Stack<T> struct {...}`; the checker makes an instance per type arguments.
	TypeParams []string
	// Constraints: the constraint of each type parameter (nil: none); nil when no parameter has one.
	Constraints []*Constraint
	Fields      []*FieldDecl
	Info        *types.StructInfo
	// Enum: an enum `type Shape enum { Circle(r float); Empty }` (nil for a struct). The parser turns it into this
	// struct: a field _tag (the number of the variant) and one field per field of a variant (_Circle_r). The fields of
	// the first variant hold a value of their type (the default value of an enum is its first variant); the fields of
	// the other variants are an Option of it (None as long as the enum is another variant), unless they are an Option
	// already.
	Enum []*EnumVariant
	// Handle: a handle type of an extern block (no fields of its own; see Handle).
	Handle *Handle
	// Primitive: `type P primitive { x, y int }`: a value like an int (no heap object), with fields of the number
	// types, bool, char and other primitives.
	Primitive bool
}

// EnumVariant is one variant of an enum: Circle(r float).
type EnumVariant struct {
	Pos     diag.Pos
	Name    string
	Params  []*Param
	Fields  []string // the names of the fields of the struct that hold Params
	Wrapped []bool   // Fields[i] is an Option of the type of Params[i]
}

type Param struct {
	Pos  diag.Pos
	Name string
	Type *TypeRef
	T    *types.Type
	Var  *Var
}

type FuncDecl struct {
	Pos     diag.Pos
	NamePos diag.Pos // the name itself (Pos is "func")
	Name    string
	// TypeParams: a generic function `func max<T>(a, b T) T` (for a method of a generic struct: the parameters of the
	// struct). The checker makes an instance per type arguments: a copy with TypeArgs (the types of the parameters),
	// and Shown as its name in messages ("max<int>").
	TypeParams  []string
	Constraints []*Constraint // as in StructDecl
	// Closure: a function made from a FuncLit; its closure object is of this struct type (a field #call with the
	// C function, then one field per captured variable), and Captures are its variables that start as those fields.
	Closure  *types.StructInfo
	Captures []*Var
	TypeArgs map[string]*types.Type
	Shown    string
	// Method: a method `func (p P) name(...)`. The receiver is then Params[0] and Recv the struct it belongs to.
	Method bool
	Recv   *types.StructInfo
	CName  string // the name of the C function (set by the checker)
	Params []*Param
	Result *TypeRef // nil = no result
	Body   *Block
	Ret    *types.Type
	// Impure: the function can (directly or through calls) overwrite a reference field of a heap object and so detach
	// an object from its parent. A pure function cannot: fields passed to it do not need to be put in rooted
	// temporaries.
	Impure bool
	Calls  []*FuncDecl
	// Consts: the constants computed at start-up that this function reads (for reachability and their order).
	// Const: this function computes such a constant (its InitFn).
	Consts []*ConstDecl
	Const  *ConstDecl
	// HasDefer: the function contains a defer (somewhere in its body).
	HasDefer bool
	Private  bool    // only usable within its own module
	Extern   bool    // implemented in C (only in the standard library); no body
	Module   *Module // the module the function is in (filled in by the checker)
	Reached  bool    // reachable from main: only those functions are generated
	// Dispatch: this is not an ordinary function but the call of an interface method (made by the checker): it picks
	// one of the methods in Dispatch by the type of the receiver (the method of struct DispatchFor[i]).
	Dispatch    []*FuncDecl
	DispatchFor []*types.StructInfo
	IsDispatch  bool
	// Foreign: a function of a C library, declared in an extern block (Extern is then true as well).
	Foreign *Foreign
}

// Extern is a block `extern "lib" { header "x.h"; type T handle "t *" free "t_free"; func f(a int) int }`: the
// functions and handle types of a C library (or of C files next to the module). The functions and types themselves
// are in File.Funcs and File.Structs (with Foreign and Handle set); this holds what is needed to compile and link.
type Extern struct {
	Pos     diag.Pos
	Lib     string   // the library: pkg-config name or -l name ("" = none, only C files or the C library)
	Headers []string // #include: "x.h" next to the module, otherwise <x.h>
	Links   []string // extra options for the linker (link "-lfoo -L/opt/lib")
	CFlags  []string // extra options for the C compiler (cflags "-DFOO")
	Sources []string // C files next to the module that are compiled with the program
	Dir     string   // the folder of the file with the block
}

// Foreign: a function `func name(params) result = "cname" free "f"` in an extern block.
type Foreign struct {
	Ext   *Extern
	CName string // the C function ("" = the same name)
	Free  string // a string result is released with this C function after it is copied ("" = it is not released)
}

// Handle: a type `type DB handle "sqlite3 *" free "sqlite3_close"` in an extern block: a cgr object that holds a C
// pointer; when the object is freed (or the free function is called on it) the pointer is released.
type Handle struct {
	Ext   *Extern
	CType string
	Free  string // "" = never released by cgr
}

// Display is the name used in messages: `f` for a function, `P.f` for a method.
func (f *FuncDecl) Display() string {
	if f.Recv != nil {
		return f.Recv.Type.String() + "." + f.Name
	}
	if f.Shown != "" {
		return f.Shown
	}
	return f.Name
}

// Import is `import "path"` or `import name "path"`.
type Import struct {
	Pos   diag.Pos
	Alias string // the name of the module in this file ("" = the last part of the path)
	Path  string
}

type File struct {
	Name    string // the source file ("" if there is none)
	Imports []*Import
	Structs []*StructDecl
	Funcs   []*FuncDecl
	Consts  []*ConstDecl
	Ifaces  []*InterfaceDecl
	Externs []*Extern
}

// InterfaceDecl is `type Name interface { m(a int) float; ... }`.
type InterfaceDecl struct {
	Pos     diag.Pos
	NamePos diag.Pos
	Name    string
	Methods []*IfaceMethodDecl
	// Terms: a constraint `type Number interface { int | float }` lists types (and other constraints); such an
	// interface can only be used as the constraint of a type parameter.
	Terms   []*TypeRef
	Private bool
	Info    *types.IfaceInfo
}

type IfaceMethodDecl struct {
	Pos    diag.Pos
	Name   string
	Params []*Param
	Result *TypeRef
}

// ConstDecl is one constant: `const name [type] = value`, or a line in a const block. In a block, a line
// without a value repeats the previous expression (and type), with the next value of iota.
type ConstDecl struct {
	Pos     diag.Pos
	Name    string
	Type    *TypeRef
	Value   Expr
	Iota    int64
	Private bool
	Module  *Module // for a constant at the top of a file
	Var     *Var    // filled in by the checker: the constant with its value
	Busy    bool    // being evaluated right now (to detect a constant that refers to itself)
	Failed  bool    // its error has been reported: uses of it report nothing more
	// A constant whose value is not known at compile time (a struct, array or map, or the result of a function) is
	// computed once when the program starts, by InitFn, into the thread-local C variable CName, and frozen.
	Runtime bool
	InitFn  *FuncDecl
	CName   string
}

// Module is one source file: the main program, a module of the project or a module of the standard library.
type Module struct {
	Path  string // the import path ("" for the main program)
	Name  string // the name of the module (the last part of the path)
	File  *File
	Parts []string // a folder module: the files it is made of (File has their declarations together)
	Std   bool     // from the standard library
	Map   bool     // a map<K, V>, made from the template (also Std)
	Lang  lang.V   // the language version it is written for (cgr.mod of its project or package; see package lang)
	ID    int      // sequence number (0 = the main program)
	// Tag makes the C names of the module unique and stable: the same module gets the same names in every program, so
	// its C code does not change when the rest of the program does (s_strings for a module of the standard library,
	// u_lib_calc for lib/calc, i_map_<hash> for an instance of a template).
	Tag   string
	Deps  map[*Import]*Module
	Scope any // used by the checker
	// Only in the main program: the translation tables of the program (translations/<language>.txt, read by load),
	// the strings of the program that can be translated (in order of first appearance, filled in by the checker) and
	// the warnings of the checker.
	Translations []Translation
	// RuntimeConsts: the constants that are computed when the program starts, in the order of computing (each one
	// after the constants it needs).
	RuntimeConsts []*ConstDecl
	TableLangs    []string // the languages that have a table (also an empty one), sorted
	TextLits      []TextLit
	Warnings      []string
	// TableWarnings: missing translations and translations of strings the program does not have. Translating is often
	// the last step, so cgrc only shows these with -translations.
	TableWarnings []string
	// Bound: the structs the program makes callable from JavaScript with w.bindAll(x) (module webview), for
	// cgrc bindings, which writes bindings.js. JSTypes: the structs those methods use, as JavaScript object types.
	Bound   []BoundAPI
	JSTypes []JSType
	// Embeds: the contents of the files of embed.file, embed.text and embed.dir (number k for embed.sysBlob(k)).
	Embeds [][]byte
}

// BoundAPI is a struct bound with w.bindAll: in the page window.Name.method(...) for every public method.
type BoundAPI struct {
	Name    string
	Methods []BoundMethod
}

// BoundMethod is one method of a bound struct, with the JavaScript types of its parameters and of what its Promise
// resolves to (in the notation of JSDoc: number, string, boolean, Array<T>, Object<string, T>, T|null, a struct name).
type BoundMethod struct {
	Pos    diag.Pos // the declaration (its comment goes into bindings.js)
	Name   string
	Params []JSField
	Result string
}

// JSField is a parameter or a field with its JavaScript type.
type JSField struct{ Name, Type string }

// JSType is a struct of cgr as a JavaScript object type.
type JSType struct {
	Name   string
	Fields []JSField
	Union  string // an enum: the type as a union ("Leaf"|{Node: {left: Tree_int, value: number}})
}

// Translation is one line of a translation table of the program: in language Lang, Source is shown as Text.
type Translation struct {
	Lang, Source, Text string
	Pos                diag.Pos
}

// TextLit is a string literal of the program that is translated when a table has it.
type TextLit struct {
	Source string
	Pos    diag.Pos
}

// TranslationKeys returns the source strings that have a translation in some table, sorted: the index of a string in
// this list is its number in the generated lookup (text.literal) and in the checker.
func TranslationKeys(trs []Translation) []string {
	seen := map[string]bool{}
	var keys []string
	for _, t := range trs {
		if !seen[t.Source] {
			seen[t.Source] = true
			keys = append(keys, t.Source)
		}
	}
	sort.Strings(keys)
	return keys
}

// CPrefix is the start of the C names of the module: "" for the main program, otherwise its Tag and __ (a Tag never
// contains __, so a name can be taken apart again: cgr_fn_u_lib_calc__div is div of lib/calc).
func (m *Module) CPrefix() string {
	if m.ID == 0 {
		return ""
	}
	return m.Tag + "__"
}

// CTag makes a C name out of a path: letters and digits stay, / becomes _, other characters (also _) _xHH.
func CTag(path string) string {
	var b []byte
	for i := 0; i < len(path); i++ {
		ch := path[i]
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
			b = append(b, ch)
		case ch == '/':
			b = append(b, '_')
		default:
			b = append(b, []byte(fmt.Sprintf("_x%02X", ch))...)
		}
	}
	return string(b)
}
