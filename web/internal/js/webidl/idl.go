// Package webidl parses Web IDL (https://webidl.spec.whatwg.org/) and
// generates Go bindings for it on the engine's API (web/internal/js):
// native functions that convert their arguments as the WebIDL algorithms
// say and call the host's Go implementation.
package webidl

// File is the definitions of one or more IDL sources.
type File struct {
	Interfaces   []*Interface // interfaces, mixins, namespaces, callback interfaces (partials merged in)
	Dictionaries []*Dictionary
	Enums        []*Enum
	Typedefs     []*Typedef
	Callbacks    []*Callback
	Includes     []Includes
}

// ExtAttr is an extended attribute: [Name], [Name=Value], [Name=(a, b)]
// or [Name(args)].
type ExtAttr struct {
	Name   string
	Value  string   // an identifier or a string/number
	Values []string // an identifier list
	Args   []*Arg   // an argument list
}

// ExtAttrs are a construct's extended attributes.
type ExtAttrs []*ExtAttr

// Get is the extended attribute named name (nil: none).
func (x ExtAttrs) Get(name string) *ExtAttr {
	for _, a := range x {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// Has reports whether there's an extended attribute named name.
func (x ExtAttrs) Has(name string) bool { return x.Get(name) != nil }

// Kind is what an Interface is.
type Kind uint8

const (
	KindInterface Kind = iota
	KindMixin
	KindNamespace
	KindCallbackInterface
	KindExtern // (an interface named in a generator's config, defined elsewhere)
)

// Interface is an interface (or mixin, namespace, callback interface).
type Interface struct {
	Kind     Kind
	Name     string
	Inherits string
	ExtAttrs ExtAttrs
	Members  []*Member
	// Mixins are the mixins it includes, in order (from includes
	// statements).
	Mixins []string
}

// MemberKind is what a Member is.
type MemberKind uint8

const (
	MemberConst MemberKind = iota
	MemberAttribute
	MemberOperation
	MemberConstructor
	MemberIterable      // iterable<V> or iterable<K, V>
	MemberAsyncIterable // async iterable<...>
	MemberMaplike
	MemberSetlike
	MemberStringifier // a bare stringifier;
)

// Special says what an operation is besides itself.
type Special uint8

const (
	SpecialNone Special = iota
	SpecialGetter
	SpecialSetter
	SpecialDeleter
)

// Member is an interface member.
type Member struct {
	Kind     MemberKind
	Name     string // "" for an unnamed special operation
	ExtAttrs ExtAttrs
	Type     *Type // const, attribute: its type; operation: its return type; iterable/maplike: the value type
	KeyType  *Type // iterable<K, V>, maplike<K, V>: the key type
	Args     []*Arg
	Value    string // a const's value

	Static      bool
	Readonly    bool
	Inherit     bool
	Stringifier bool // a stringifier attribute or operation
	Special     Special
}

// Arg is an operation's argument.
type Arg struct {
	Name     string
	Type     *Type
	ExtAttrs ExtAttrs
	Optional bool
	Variadic bool
	Default  *Default // (optional)
}

// DefaultKind is what a default value is.
type DefaultKind uint8

const (
	DefaultNull DefaultKind = iota
	DefaultBool
	DefaultNumber
	DefaultString
	DefaultEmptySeq  // []
	DefaultEmptyDict // {}
	DefaultUndefined
)

// Default is an optional argument's or dictionary member's default.
type Default struct {
	Kind  DefaultKind
	Value string // the literal (a string's without quotes)
}

// Type is an IDL type.
type Type struct {
	Name     string  // a builtin ("DOMString", "long", "unsigned long", "any", ...) or an identifier; "sequence", "record", "Promise", "FrozenArray", "ObservableArray"; "" for a union
	Params   []*Type // a generic's parameters
	Union    []*Type // a union's members
	Nullable bool
	ExtAttrs ExtAttrs // type annotations ([Clamp], [EnforceRange], [LegacyNullToEmptyString], [AllowShared])
}

// Dictionary is a dictionary.
type Dictionary struct {
	Name     string
	Inherits string
	ExtAttrs ExtAttrs
	Members  []*DictMember
}

// DictMember is a dictionary member.
type DictMember struct {
	Name     string
	Type     *Type
	Required bool
	Default  *Default
	ExtAttrs ExtAttrs
}

// Enum is an enumeration.
type Enum struct {
	Name   string
	Values []string
}

// Typedef is a typedef.
type Typedef struct {
	Name string
	Type *Type
}

// Callback is a callback function.
type Callback struct {
	Name     string
	Return   *Type
	Args     []*Arg
	ExtAttrs ExtAttrs
}

// Includes is "A includes B;".
type Includes struct{ Target, Mixin string }
