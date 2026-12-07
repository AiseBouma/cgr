package types

// ---------- shapes: what the language allows with a value, per kind of type ----------
//
// Several kinds of type are a Struct to the compiler (a map, a set, a tuple, an enum, a handle of a C library and an
// ordinary struct), so a check that asks t.Kind alone mixes them up, and one that asks IsMap, IsSet, ... must ask in
// the right order. Shape gives every type exactly one shape, in one place, and Shapes says per shape what x.copy(),
// a worker, a map key, JSON, == and println do with it. The checks of the compiler (copy and clone, sending to a
// worker, map keys and set elements, JSON, ==, println, completion, struct literals) read this table, so a new kind of
// type is mostly a new row here, not a change in ten places.

type Shape uint8

const (
	ShVoid   Shape = iota
	ShNumber       // an integer
	ShFloat
	ShBool
	ShChar
	ShString
	ShArray
	ShOption
	ShResult
	ShChan
	ShLink
	ShFunc
	ShInterface
	ShMap
	ShSet
	ShTuple
	ShEnum
	ShHandle
	ShStruct
	ShPrimitive // a struct that is a value (type P primitive {...})
	NumShapes
)

// Shape gives the shape of t.
func (t *Type) Shape() Shape {
	switch t.Kind {
	case Int, Uint, Byte, UntypedInt:
		return ShNumber
	case Float:
		return ShFloat
	case Bool:
		return ShBool
	case Char:
		return ShChar
	case String:
		return ShString
	case Array:
		return ShArray
	case Option:
		return ShOption
	case Result:
		return ShResult
	case Chan:
		return ShChan
	case Link:
		return ShLink
	case Func:
		return ShFunc
	case Interface:
		return ShInterface
	case Struct:
		s := t.Struct
		switch {
		case s.MapKey != nil:
			return ShMap
		case s.SetElem != nil:
			return ShSet
		case s.Tuple != nil:
			return ShTuple
		case s.Variants != nil:
			return ShEnum
		case s.Handle != nil:
			return ShHandle
		case s.Primitive:
			return ShPrimitive
		}
		return ShStruct
	}
	return ShVoid
}

// KeyRule: can a value be a map key (or a set element)?
type KeyRule uint8

const (
	KeyNo     KeyRule = iota
	KeyValue          // as it is (a number, bool, char, string)
	KeyFields         // a struct: when all its fields can (the key is a copy)
)

// EqRule: what == does.
type EqRule uint8

const (
	EqValue    EqRule = iota // compared directly (numbers, strings; an enum without fields: its tag)
	EqContent                // a generated function compares the content (see check/equal.go)
	EqParts                  // equal when the values inside are (Option, Result, tuple)
	EqIdentity               // the same object (inside a value; also with == for a channel or a handle)
)

// ShapeInfo is what the language allows with values of one shape. A message with %s gets the type.
type ShapeInfo struct {
	Name string // in messages: "a map"
	// NoCopy: why x.copy() is not possible ("" = a new object with the same fields, elements or entries).
	NoCopy string
	// NoSend: why a value cannot go to another worker or be cloned ("" = it is copied, with what it contains).
	NoSend string
	// Key: whether it can be a map key; NoKey: the reason when it is a struct of the compiler that cannot.
	Key   KeyRule
	NoKey string
	// NoJSON: it cannot be converted to JSON; JSONWhy explains why (may be "").
	NoJSON  bool
	JSONWhy string
	// Eq: what == compares; NoEq: == is not possible (only inside a value, where it compares the object).
	Eq   EqRule
	NoEq bool
	// Opaque: println shows <Type>, and the fields (hidden ones) are not offered by completion.
	Opaque bool
	// NoLiteral: why T{...} is not possible ("" = it is).
	NoLiteral string
}

const valueNoCopy = "%s is a value, not a reference: b := a already is a copy"

// Shapes holds the rules per shape (a test checks that every shape has its row).
var Shapes = [NumShapes]ShapeInfo{
	ShVoid:      {Name: "no value", NoCopy: valueNoCopy, NoJSON: true, NoEq: true},
	ShNumber:    {Name: "an integer", NoCopy: valueNoCopy, Key: KeyValue},
	ShFloat:     {Name: "a float", NoCopy: valueNoCopy},
	ShBool:      {Name: "a bool", NoCopy: valueNoCopy, Key: KeyValue},
	ShChar:      {Name: "a char", NoCopy: valueNoCopy, Key: KeyValue},
	ShString:    {Name: "a string", NoCopy: "a string is immutable: it never needs a copy (b := a is enough)", Key: KeyValue},
	ShArray:     {Name: "an array", Eq: EqContent},
	ShOption:    {Name: "an Option", NoCopy: "copy works on structs, arrays and maps, not on %s; use clone() for a copy of what it holds", Eq: EqParts},
	ShResult:    {Name: "a Result", NoCopy: "copy works on structs, arrays and maps, not on %s; use clone() for a copy of what it holds", NoJSON: true, Eq: EqParts},
	ShChan:      {Name: "a channel", NoCopy: valueNoCopy, NoSend: "%s belongs to one worker", NoJSON: true, Eq: EqIdentity, Opaque: true},
	ShLink:      {Name: "a link", NoCopy: valueNoCopy, NoJSON: true, Eq: EqIdentity, NoEq: true, Opaque: true},
	ShFunc:      {Name: "a function", NoCopy: valueNoCopy, NoJSON: true, Eq: EqIdentity, NoEq: true, Opaque: true},
	ShInterface: {Name: "an interface", NoCopy: valueNoCopy, NoSend: "interface %s can point to a value of any type (also one that cannot be copied)", NoJSON: true, Eq: EqContent},
	ShMap:       {Name: "a map", NoKey: "a map is not a key", Eq: EqContent},
	ShSet:       {Name: "a set", NoKey: "a set is not a key", Eq: EqContent},
	ShTuple:     {Name: "a tuple", Key: KeyFields, Eq: EqParts},
	ShEnum:      {Name: "an enum", Key: KeyFields, Eq: EqContent},
	ShHandle: {Name: "a handle", NoCopy: "%s is a handle of a C object: it cannot be copied (b := a refers to the same one)",
		NoSend: "%s holds a C pointer that belongs to this worker", NoKey: "a handle of a C object is not a key",
		NoJSON: true, JSONWhy: "it is a handle of a C object", Eq: EqIdentity, Opaque: true,
		NoLiteral: "%s is a handle: only the C functions of its extern block make one"},
	ShStruct: {Name: "a struct", Key: KeyFields, Eq: EqContent},
	ShPrimitive: {Name: "a primitive", NoCopy: "%s is a primitive, a value: b := a already is a copy", Key: KeyFields, Eq: EqValue,
		NoLiteral: ""},
}

// Info gives the rules for the shape of t.
func (t *Type) Info() *ShapeInfo { return &Shapes[t.Shape()] }

// EqOf gives what == does on t (an enum without fields compares its tag).
func EqOf(t *Type) EqRule {
	if t.Shape() == ShEnum && !t.Struct.HasData() {
		return EqValue
	}
	return t.Info().Eq
}

// Comparable: can values of t be compared with ==? Every type except functions and links, and an Option, Result
// or tuple of those (inside a struct, array or map a function is compared as the same function).
func Comparable(t *Type) bool {
	in := t.Info()
	if in.NoEq {
		return false
	}
	if in.Eq == EqParts {
		for _, p := range eqParts(t) {
			if !Comparable(p) {
				return false
			}
		}
	}
	return true
}

func eqParts(t *Type) []*Type {
	switch t.Shape() {
	case ShOption:
		return []*Type{t.Elem}
	case ShResult:
		return []*Type{t.Elem, t.Err}
	case ShTuple:
		return t.Struct.Tuple
	}
	return nil
}
