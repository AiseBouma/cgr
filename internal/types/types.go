// Package types describes the type system of the language.
package types

import (
	"strconv"

	"cgr/internal/diag"
)

type Kind int

const (
	Invalid    Kind = iota
	Bool            // bool   -> bool
	Int             // int    -> int64_t
	Byte            // byte   -> uint8_t
	Float           // float  -> double (64-bit IEEE 754)
	Char            // char   -> int32_t: one Unicode character (code point), UTF-8 inside a string
	String          // string -> immutable UTF-8 text, a heap object
	Chan            // chan T -> a channel between coroutines, a heap object
	Link            // link T -> a channel between workers (threads); values are copied
	Array           // []T: a growable array, a heap object ([]byte is []T with T = byte)
	Struct          // struct -> heap object
	Option          // Option<T>: Some(x) or None
	Result          // Result<T, E>: Ok(x) or Err(e), a heap object
	Void            // no value (function without a result)
	UntypedInt      // an integer constant that is not yet bound to a type
	Interface       // an interface: a reference to a struct object that has the methods (dynamic type)
	Func            // func(int) bool: a (named) function as a value; a function pointer in C
	Uint            // uint   -> uint64_t: unsigned, wraps on overflow
)

type Type struct {
	Kind   Kind
	Struct *StructInfo // only for Kind == Struct
	Elem   *Type       // Option: the type of Some; Result: the type of Ok; Array: the element type
	Err    *Type       // only for Result: the type of Err
	Iface  *IfaceInfo  // only for Kind == Interface
	Params []*Type     // only for Kind == Func
	Ret    *Type       // only for Kind == Func (TVoid without a result)
}

var funcTypes = map[string]*Type{}

// Funcs holds all function types in order of creation (a type after the types that occur in it).
var Funcs []*Type

// NewFunc returns the (unique) function type with these parameters and this result.
func NewFunc(params []*Type, ret *Type) *Type {
	t := &Type{Kind: Func, Params: params, Ret: ret}
	key := t.Mangle()
	if u, ok := funcTypes[key]; ok {
		return u
	}
	funcTypes[key] = t
	Funcs = append(Funcs, t)
	return t
}

// IfaceInfo describes an interface: a name and the methods a struct must have to belong to it.
type IfaceInfo struct {
	Pos            diag.Pos
	Name           string
	Methods        []*IfaceMethod
	Type           *Type
	Module, Prefix string // as in StructInfo
	Private        bool
	// Union: a constraint `type Number interface { int | float }`: only usable as the constraint of a type parameter.
	Union     bool
	UnionText string // its types as written: int | float
}

type IfaceMethod struct {
	Pos    diag.Pos
	Name   string
	Params []*Type // without the receiver
	Ret    *Type
}

func NewIface(name string) *IfaceInfo {
	i := &IfaceInfo{Name: name}
	i.Type = &Type{Kind: Interface, Iface: i}
	return i
}

func (i *IfaceInfo) Method(name string) *IfaceMethod {
	for _, m := range i.Methods {
		if m.Name == name {
			return m
		}
	}
	return nil
}

// Signature is a method as written in the interface: area() float, scale(f float).
func (m *IfaceMethod) Signature() string {
	s := m.Name + "("
	for i, p := range m.Params {
		if i > 0 {
			s += ", "
		}
		s += p.String()
	}
	s += ")"
	if m.Ret.Kind != Void {
		s += " " + m.Ret.String()
	}
	return s
}

// HasDefault: does this type have a default value? An interface does not (there is no nil), so neither does a struct
// with an interface field, nor a Result whose Ok type has none (the default value of a Result is Ok(default)).
func HasDefault(t *Type) bool { return hasDefault(t, map[*StructInfo]bool{}) }

func hasDefault(t *Type, seen map[*StructInfo]bool) bool {
	switch t.Kind {
	case Interface, Func:
		return false
	case Result:
		return hasDefault(t.Elem, seen)
	case Struct:
		if seen[t.Struct] {
			return true
		}
		seen[t.Struct] = true
		for _, f := range t.Struct.Fields {
			if !hasDefault(f.Type, seen) {
				return false
			}
		}
	}
	return true
}

var (
	TBool       = &Type{Kind: Bool}
	TInt        = &Type{Kind: Int}
	TByte       = &Type{Kind: Byte}
	TUint       = &Type{Kind: Uint}
	TFloat      = &Type{Kind: Float}
	TChar       = &Type{Kind: Char}
	TString     = &Type{Kind: String}
	TBytes      = &Type{Kind: Array, Elem: TByte} // []byte: type number 0 in the runtime, also for strings
	TVoid       = &Type{Kind: Void}
	TUntypedInt = &Type{Kind: UntypedInt}
)

type Field struct {
	Pos   diag.Pos // where it is declared
	Name  string
	Type  *Type
	CName string
	// HeapIdx is the index of this field among the heap fields of its struct (or -1 for a field that is not of a heap type).
	// For every object the runtime records which heap field of which owner points to it.
	HeapIdx int
}

type StructInfo struct {
	Pos    diag.Pos // where it is declared (the name; for an editor)
	Name   string
	Fields []*Field
	Type   *Type
	// Module is the name of the module for messages ("" in the main program), Prefix makes the C name unique
	// (two modules may have a struct with the same name), Private: only usable within its own module.
	Module, Prefix string
	Private        bool
	// Tuple: this struct is the tuple (Tuple[0], Tuple[1], ...) (made from a template, fields e0, e1, ...).
	Tuple []*Type
	// MapKey and MapVal: this struct is map<MapKey, MapVal> (made from the template); otherwise nil.
	MapKey, MapVal *Type
	// SetElem: this struct is set<SetElem> (made from the template); otherwise nil.
	SetElem *Type
	// An instance of a generic struct: Generic identifies the generic declaration, Args are the type arguments,
	// Shown is its name in messages ("Stack<int>"; Name is unique and fit for C).
	Generic any
	Args    []*Type
	Shown   string
	// Variants: this struct holds an enum (see ast.StructDecl.Enum); nil for a struct.
	Variants []*Variant
	// Handle: a handle type of an extern block: one hidden field #p with the C pointer.
	Handle *HandleInfo
	// Primitive: a value type (type P primitive {...}): stored inline as a C struct, not on the heap.
	Primitive bool
}

// IsPrimitive: is t a primitive (a struct that is a value)?
func (t *Type) IsPrimitive() bool { return t.Kind == Struct && t.Struct.Primitive }

// HandleInfo: the C type of the pointer a handle holds and the C function that releases it ("" = none).
type HandleInfo struct {
	CType, Free string
}

// IsHandle: is t a handle type of an extern block (a C pointer)?
func (t *Type) IsHandle() bool { return t.Kind == Struct && t.Struct.Handle != nil }

// Variant is one variant of an enum: its number (Tag), the names and types of its fields, and the fields of the
// struct that hold them (Wrapped: as an Option).
type Variant struct {
	Pos     diag.Pos
	Name    string
	Tag     int
	Params  []string
	Types   []*Type
	Fields  []*Field
	Wrapped []bool
}

// IsEnum: is t an enum?
func (t *Type) IsEnum() bool { return t.Kind == Struct && t.Struct.Variants != nil }

// Variant gives the variant with this name, or nil.
func (s *StructInfo) Variant(name string) *Variant {
	for _, v := range s.Variants {
		if v.Name == name {
			return v
		}
	}
	return nil
}

// HasData: does a variant of the enum have fields?
func (s *StructInfo) HasData() bool {
	for _, v := range s.Variants {
		if len(v.Params) > 0 {
			return true
		}
	}
	return false
}

// IsMap: is t a map<K, V>?
func (t *Type) IsMap() bool { return t.Kind == Struct && t.Struct.MapKey != nil }

// IsSet: is t a set<T>?
func (t *Type) IsSet() bool { return t.Kind == Struct && t.Struct.SetElem != nil }

// IsMapOrSet: is t a map or a set (a struct from a template whose fields are hidden)?
func (t *Type) IsMapOrSet() bool { return t.IsMap() || t.IsSet() }

// IsTuple: is t a tuple, (int, string)?
func (t *Type) IsTuple() bool { return t.Kind == Struct && t.Struct.Tuple != nil }

func NewStruct(name string) *StructInfo {
	s := &StructInfo{Name: name}
	s.Type = &Type{Kind: Struct, Struct: s}
	return s
}

// Display is the name in messages: Stack<int> for an instance of a generic struct.
func (s *StructInfo) Display() string {
	if s.Shown != "" {
		return s.Shown
	}
	return s.Name
}

func (s *StructInfo) Field(name string) *Field {
	for _, f := range s.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Instances of Option and Result are made unique per compilation, so types can be compared with ==.
var (
	optionTypes = map[*Type]*Type{}
	resultTypes = map[[2]*Type]*Type{}
	arrayTypes  = map[*Type]*Type{TByte: TBytes}
	// Arrays holds all array instances except []byte (which has the fixed type number 0 in the runtime).
	Arrays    []*Type
	chanTypes = map[*Type]*Type{}
	// Chans holds all channel types (chan T).
	Chans     []*Type
	linkTypes = map[*Type]*Type{}
	// Links holds all link types (link T).
	Links []*Type
	// Results holds all Result instances in order of creation; codegen generates a struct for each instance.
	Results []*Type
	// Options holds all Option instances with a scalar element (Option<int> etc.); those are values without a heap object.
	Options []*Type
)

// Reset clears the instances of a previous compilation.
func Reset() {
	optionTypes = map[*Type]*Type{}
	resultTypes = map[[2]*Type]*Type{}
	arrayTypes = map[*Type]*Type{TByte: TBytes}
	Arrays = nil
	chanTypes = map[*Type]*Type{}
	Chans = nil
	linkTypes = map[*Type]*Type{}
	Links = nil
	Results = nil
	Options = nil
	funcTypes = map[string]*Type{}
	Funcs = nil
}

func NewOption(elem *Type) *Type {
	if t, ok := optionTypes[elem]; ok {
		return t
	}
	t := &Type{Kind: Option, Elem: elem}
	optionTypes[elem] = t
	if !elem.IsHeap() {
		Options = append(Options, t)
	}
	return t
}

func NewArray(elem *Type) *Type {
	if t, ok := arrayTypes[elem]; ok {
		return t
	}
	t := &Type{Kind: Array, Elem: elem}
	arrayTypes[elem] = t
	Arrays = append(Arrays, t)
	return t
}

func NewChan(elem *Type) *Type {
	if t, ok := chanTypes[elem]; ok {
		return t
	}
	t := &Type{Kind: Chan, Elem: elem}
	chanTypes[elem] = t
	Chans = append(Chans, t)
	return t
}

func NewLink(elem *Type) *Type {
	if t, ok := linkTypes[elem]; ok {
		return t
	}
	t := &Type{Kind: Link, Elem: elem}
	linkTypes[elem] = t
	Links = append(Links, t)
	return t
}

// IsChanLike: a chan or a link (the same operations: <-, close, len, range, select).
func (t *Type) IsChanLike() bool { return t.Kind == Chan || t.Kind == Link }

func NewResult(ok, err *Type) *Type {
	key := [2]*Type{ok, err}
	if t, found := resultTypes[key]; found {
		return t
	}
	t := &Type{Kind: Result, Elem: ok, Err: err}
	resultTypes[key] = t
	Results = append(Results, t)
	return t
}

// IsHeap: values of this type are references to a heap object. An Option<T> with a heap type T is
// itself a reference as well (NULL for None); an Option<int> is a plain value.
func (t *Type) IsHeap() bool {
	switch t.Kind {
	case Struct:
		return !t.Struct.Primitive
	case Array, Result, String, Chan, Link, Interface, Func:
		return true
	case Option:
		return t.Elem.IsHeap()
	}
	return false
}

// IsNullable: an Option whose None is represented as a NULL reference.
func (t *Type) IsNullable() bool { return t.Kind == Option && t.Elem.IsHeap() }

func (t *Type) IsInteger() bool {
	return t.Kind == Int || t.Kind == Byte || t.Kind == Uint || t.Kind == UntypedInt
}

func (t *Type) IsFloat() bool { return t.Kind == Float }

// IsNumeric: an integer or a float (arithmetic and ordering with < etc. work on both).
func (t *Type) IsNumeric() bool { return t.IsInteger() || t.Kind == Float }

func (t *Type) String() string {
	switch t.Kind {
	case Bool:
		return "bool"
	case Int:
		return "int"
	case Byte:
		return "byte"
	case Uint:
		return "uint"
	case Float:
		return "float"
	case Char:
		return "char"
	case String:
		return "string"
	case Chan:
		return "chan " + t.Elem.String()
	case Link:
		return "link " + t.Elem.String()
	case Array:
		return "[]" + t.Elem.String()
	case Struct:
		if t.Struct.MapKey != nil {
			return "map<" + t.Struct.MapKey.String() + ", " + t.Struct.MapVal.String() + ">"
		}
		if t.Struct.SetElem != nil {
			return "set<" + t.Struct.SetElem.String() + ">"
		}
		if t.Struct.Tuple != nil {
			s := "("
			for i, e := range t.Struct.Tuple {
				if i > 0 {
					s += ", "
				}
				s += e.String()
			}
			return s + ")"
		}
		name := t.Struct.Name
		if t.Struct.Shown != "" {
			name = t.Struct.Shown
		}
		if t.Struct.Module != "" {
			return t.Struct.Module + "." + name
		}
		return name
	case Func:
		s := "func("
		for i, p := range t.Params {
			if i > 0 {
				s += ", "
			}
			s += p.String()
		}
		s += ")"
		if t.Ret.Kind != Void {
			s += " " + t.Ret.String()
		}
		return s
	case Interface:
		if t.Iface.Module != "" {
			return t.Iface.Module + "." + t.Iface.Name
		}
		return t.Iface.Name
	case Option:
		return "Option<" + t.Elem.String() + ">"
	case Result:
		return "Result<" + t.Elem.String() + ", " + t.Err.String() + ">"
	case Void:
		return "(no value)"
	case UntypedInt:
		return "constant"
	}
	return "?"
}

// Mangle returns a name usable in C identifiers (unique per type).
func (t *Type) Mangle() string {
	switch t.Kind {
	case Bool:
		return "bool"
	case Int:
		return "int"
	case Byte:
		return "byte"
	case Uint:
		return "uint"
	case Float:
		return "float"
	case Char:
		return "char"
	case String:
		return "string"
	case Chan:
		m := t.Elem.Mangle()
		return "Chan" + strconv.Itoa(len(m)) + "_" + m
	case Link:
		m := t.Elem.Mangle()
		return "Link" + strconv.Itoa(len(m)) + "_" + m
	case Array:
		if t == TBytes {
			return "bytes"
		}
		m := t.Elem.Mangle()
		return "Arr" + strconv.Itoa(len(m)) + "_" + m
	case Struct:
		return "S" + t.Struct.Prefix + t.Struct.Name
	case Interface:
		return "I" + t.Iface.Prefix + t.Iface.Name
	case Func:
		s := ""
		for _, p := range t.Params {
			m := p.Mangle()
			s += strconv.Itoa(len(m)) + "_" + m
		}
		r := "v"
		if t.Ret.Kind != Void {
			r = t.Ret.Mangle()
		}
		s += "R" + r
		return "Fn" + strconv.Itoa(len(s)) + "_" + s
	case Option:
		m := t.Elem.Mangle()
		return "Opt" + strconv.Itoa(len(m)) + "_" + m
	case Result:
		a, b := t.Elem.Mangle(), t.Err.Mangle()
		return "Res" + strconv.Itoa(len(a)) + "_" + a + "_" + b
	}
	return "x"
}
