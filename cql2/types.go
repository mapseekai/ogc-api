// Package cql2 parses a bounded, backend-independent CQL2 profile. It does not
// evaluate expressions, generate database queries, or perform reprojection.
package cql2

import (
	"encoding/json"

	"github.com/mapseekai/ogc-api/common"
)

// Standard CQL2 encodings supported by Parse.
const (
	Text Language = "cql2-text"
	JSON Language = "cql2-json"
)

// Scalar, spatial and temporal types understood by this parser.
const (
	String       Type = "string"
	Number       Type = "number"
	Integer      Type = "integer"
	Boolean      Type = "boolean"
	Date         Type = "date"
	Timestamp    Type = "timestamp"
	GeometryType Type = "geometry"
	IntervalType Type = "interval"
)

// Basic comparison and logical operators are always supported. Other operators
// must be explicitly enabled in Options.Operators by the external reader.
const (
	And           Operator = "and"
	Or            Operator = "or"
	Not           Operator = "not"
	Equal         Operator = "="
	NotEqual      Operator = "<>"
	Less          Operator = "<"
	LessEqual     Operator = "<="
	Greater       Operator = ">"
	GreaterEqual  Operator = ">="
	IsNull        Operator = "isNull"
	Like          Operator = "like"
	Between       Operator = "between"
	In            Operator = "in"
	SIntersects   Operator = "s_intersects"
	SEquals       Operator = "s_equals"
	SDisjoint     Operator = "s_disjoint"
	STouches      Operator = "s_touches"
	SWithin       Operator = "s_within"
	SOverlaps     Operator = "s_overlaps"
	SCrosses      Operator = "s_crosses"
	SContains     Operator = "s_contains"
	TAfter        Operator = "t_after"
	TBefore       Operator = "t_before"
	TContains     Operator = "t_contains"
	TDisjoint     Operator = "t_disjoint"
	TDuring       Operator = "t_during"
	TEquals       Operator = "t_equals"
	TFinishedBy   Operator = "t_finishedBy"
	TFinishes     Operator = "t_finishes"
	TIntersects   Operator = "t_intersects"
	TMeets        Operator = "t_meets"
	TMetBy        Operator = "t_metBy"
	TOverlappedBy Operator = "t_overlappedBy"
	TOverlaps     Operator = "t_overlaps"
	TStartedBy    Operator = "t_startedBy"
	TStarts       Operator = "t_starts"
)

// Text-only operators enabled through TextDialect.
const (
	ILike      Operator = "ilike"
	Add        Operator = "+"
	Subtract   Operator = "-"
	Multiply   Operator = "*"
	Divide     Operator = "/"
	UnaryPlus  Operator = "+u"
	UnaryMinus Operator = "-u"
)

// Expression node kinds.
const (
	Property    Kind = "property"
	LiteralKind Kind = "literal"
	Operation   Kind = "operation"
	Function    Kind = "function"
)

// Language identifies a standard CQL2 wire encoding.
type Language string

// Type distinguishes property and literal types; Integer describes a queryable.
type Type string

// Operator uses the canonical CQL2 JSON spelling for standard operations.
type Operator string

// Kind distinguishes property references, typed literals, operations and functions.
type Kind string

// Expression is an owned syntax tree, not an executable query. Exactly one of
// Property/PropertyType, Literal, or Operator/Args is populated according to Kind. IN stores
// its non-empty list as Args[1:]. NOT IN/LIKE/BETWEEN and IS NOT NULL use Not.
// Function nodes store the declared lowercase name in Operator and arguments in Args.
// Returned trees have no mutable aliases to input, policy, or another request.
// The owner may retain a tree indefinitely, including beyond an API Handle call.
type Expression struct {
	Kind         Kind
	Property     string
	PropertyType Type
	Literal      *Literal
	Operator     Operator
	Args         []Expression
}

// Literal holds a typed value. Text is used for string/date/timestamp. Number
// is an exact decimal or scientific value in JSON number syntax. It is
// normally normalized. LexicalNumbers keeps its original exponent and scale
// for forwarding. Dates retain day granularity. Test runtime NULL with IsNull.
type Literal struct {
	Type     Type
	Text     string
	Number   json.Number
	Boolean  bool
	Geometry *Geometry
	Interval *Interval
	// NumberSpelling optionally records the original scalar numeric token.
	// Number and NumberSpelling represent the same value.
	NumberSpelling string `json:",omitempty"`
}

// Geometry holds validated Simple Feature coordinate structure, not topology.
// Type is a GeoJSON geometry name, or "BBox". BBox is a spatial literal, NOT the
// Part 1 feature bbox predicate. CRS is normalized per literal (CRS84/CRS84h).
// GeometryCollection uses Geometries; BBox uses Bounds; others use Coordinates.
// CRSDefinition records native axes/dimension; coordinates are never rewritten.
type Geometry struct {
	Type string
	CRS  string
	// CRSDefinition retains declared native axes/dimensions, without transformation.
	CRSDefinition common.CRS
	Coordinates   Coordinates
	Bounds        []json.Number
	Envelope      []json.Number
	Geometries    []Geometry
}

// Coordinates represents GeoJSON nesting without interface{} or float rounding.
// A position uses Position; all higher coordinate levels use Children.
type Coordinates struct {
	Position []json.Number
	Children []Coordinates
}

// Interval stores literal temporal endpoints; nil means the open ".." bound.
// Non-nil endpoints are Date or Timestamp literals with matching granularity.
type Interval struct {
	Start *Literal
	End   *Literal
}

// Limits bounds input before allocation and recursion. Zero selects finite defaults.
// MaxNodes also bounds JSON values and coordinate containers, not only AST nodes.
// Nonzero values may lower, but never raise, the hard defaults.
type Limits struct {
	MaxBytes int `json:"maxBytes"`
	MaxDepth int `json:"maxDepth"`
	MaxNodes int `json:"maxNodes"`
}

// ParseResult contains the normalized expression and optional Text literal spans.
type ParseResult struct {
	Expression Expression
	Literals   []LiteralSpan
}

// LiteralSpan identifies a literal by a half-open UTF-8 byte interval in the
// original Text input and a path of zero-based indices into Expression.Args.
// An empty path denotes the root. A compound literal has one span for the whole
// literal. Keep the input separately to recover the source spelling.
type LiteralSpan struct {
	Start int
	End   int
	Path  []int
}

// PropertyResolver returns the type of a decoded property name and whether the
// property is available. Lookups are cached for one call. A resolver shared by
// concurrent calls must be safe for concurrent use.
type PropertyResolver func(name string) (Type, bool)

// TextDialect opts into extensions to CQL2 Text. Its zero value is the standard
// parser profile. Each extension is independent and applies only to Text.
type TextDialect struct {
	// Arithmetic permits binary +, -, *, /, and scalar grouping.
	Arithmetic bool
	// UnarySigns permits prefix + and - on scalar expressions and scalar
	// grouping. A sign attached to a numeric literal needs neither option.
	UnarySigns bool
	// ILike permits the case-insensitive string predicate ILIKE.
	ILike bool
	// LiteralBackslashes preserves backslashes in character literals. Use two
	// adjacent apostrophes to represent an apostrophe in this mode.
	LiteralBackslashes bool
	// CoerceStringLiterals converts well-formed strings to the required scalar
	// type in comparisons, IN lists, BETWEEN bounds, and function arguments.
	CoerceStringLiterals bool
	// Functions declares fixed signatures keyed by lowercase ASCII identifiers.
	// Function calls look up these names case-insensitively.
	Functions map[string]FunctionSignature
}

// FunctionSignature declares argument and result types for a function call.
// An empty Parameters slice means the function takes no arguments.
type FunctionSignature struct {
	Parameters []Type
	Returns    Type
}

// Options declares queryable types and reader-supported extensions. A missing
// property is rejected; no database schema is inferred. Operators nil enables
// only Basic CQL2; binary scalar comparisons default to property/literal.
// IsNull accepts supported values and boolean expressions in both encodings.
// CRS empty uses CRS84 for 2D literals and CRS84h for 3D literals. Explicit CRS
// must match dimension. Additional systems require matching CRSDefinition metadata.
// Options are borrowed for the call and never retained by a returned expression.
type Options struct {
	Properties map[string]Type
	Operators  []Operator
	// PropertyComparisons allows property references in subsequent scalar
	// operands and comparisons without any property references.
	PropertyComparisons bool
	// QuotedPropertyNames allows double-quoted declared names in CQL2 Text.
	// Names must be nonempty UTF-8 without NUL.
	QuotedPropertyNames bool
	// AlwaysQuotePropertyNames makes EncodeText double-quote every property.
	// It does not change the input dialect. QuotedPropertyNames is still
	// required for names outside the identifier grammar.
	AlwaysQuotePropertyNames bool
	// PreserveNumberSpelling records scalar numeric tokens in Text and JSON
	// input. EncodeText reuses a recorded spelling only after validating it
	// against the normalized Number. Geometry coordinates are unaffected.
	PreserveNumberSpelling bool
	// LexicalNumbers preserves CQL2 Text scalar numeric tokens for forwarding
	// and lets EncodeText emit them unchanged. It uses the byte limits without
	// applying MaxExponent to those tokens. JSON, quoted strings and coordinates
	// retain their usual validation. Integer function arguments still require
	// bounded, integral values.
	LexicalNumbers bool
	// NumberLimits bounds each scalar numeric token, including coerced
	// strings. It does not affect coordinates or change the total Limits.
	NumberLimits NumberLimits
	// ExplicitLogicalGrouping makes EncodeText parenthesize nested AND, OR
	// and NOT operations even when normal precedence would allow omission.
	ExplicitLogicalGrouping bool
	CRS                     string
	// CRSDefinition is required for a non-default CRS and must match CRS exactly.
	// Zero retains standard CRS84/CRS84h handling. It never enables an authority
	// alias or causes coordinate conversion; returned geometry owns the metadata.
	CRSDefinition common.CRS
	Limits        Limits
	// ResolveProperty supplies queryable types instead of a static map. Properties
	// must be nil when a resolver is set.
	ResolveProperty PropertyResolver
	TextDialect     TextDialect
}
