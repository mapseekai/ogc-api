package cql2

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mapseekai/ogc-api/common"
)

const (
	maxBytes             = 64 << 10
	maxDepth             = 64
	maxNodes             = 4096
	maxFunctionNameBytes = 64
	crs84                = common.CRS84
	crs84h               = common.CRS84h
)

// ErrInvalid identifies invalid, unsupported, or over-budget filter input.
// Errors never echo input values; callers may expose a generic parameter error.
var ErrInvalid = errors.New("invalid CQL2 expression")

// Parse and EncodeText errors also match one of these more specific categories.
var (
	ErrSyntax          = errors.New("CQL2 syntax")
	ErrEncoding        = errors.New("CQL2 input encoding")
	ErrUnsupported     = errors.New("CQL2 capability disabled")
	ErrUnknownProperty = errors.New("CQL2 unknown property")
	ErrType            = errors.New("CQL2 type or value")
	ErrByteLimit       = errors.New("CQL2 byte limit")
	ErrNodeLimit       = errors.New("CQL2 node limit")
	ErrDepthLimit      = errors.New("CQL2 depth limit")
	ErrInvalidOptions  = errors.New("CQL2 options")
	ErrUnrepresentable = errors.New("CQL2 expression has no equivalent Text encoding")
)

// Parse decodes, validates and normalizes either encoding into the same tree.
// It is concurrency-safe when the caller does not mutate Options during a call.
// All extension operators are opt-in; Parse never evaluates a predicate.
func Parse(input string, language Language, options Options) (Expression, error) {
	return parse(input, language, &options, nil)
}

// ParseWithSource parses like Parse and, for Text, records AST literals in source
// order. JSON returns a nil Literals slice. The result holds no input reference.
// The number of spans and each path length are bounded by the parse limits.
func ParseWithSource(input string, language Language, options Options) (ParseResult, error) {
	var spans map[*Literal]LiteralSpan
	if language == Text {
		spans = make(map[*Literal]LiteralSpan)
	}
	expression, err := parse(input, language, &options, spans)
	if err != nil {
		return ParseResult{}, err
	}
	result := ParseResult{Expression: expression}
	if len(spans) != 0 {
		result.Literals = appendLiteralSpans(nil, expression, nil, spans)
	}
	return result, nil
}

func parse(input string, language Language, options *Options, spans map[*Literal]LiteralSpan) (Expression, error) {
	limits, err := options.Limits.normalized()
	if err != nil {
		return Expression{}, err
	}
	if len(input) > limits.MaxBytes {
		return Expression{}, classified(ErrByteLimit, "input size")
	}
	if len(input) == 0 {
		return Expression{}, invalid("empty input")
	}
	if !utf8.ValidString(input) {
		return Expression{}, classified(ErrEncoding, "input encoding")
	}
	if err := options.Validate(); err != nil {
		return Expression{}, err
	}
	state := validation{options: options, limits: limits}
	var expression Expression
	var disabled error
	switch language {
	case Text:
		state.dialect = &options.TextDialect
		expression, disabled, err = parseText(input, limits, options, spans)
	case JSON:
		expression, err = parseJSON(input, limits, options)
	default:
		err = classified(ErrInvalidOptions, "filter language")
	}
	if err != nil {
		return Expression{}, err
	}
	typ, err := state.expression(&expression, 1)
	if err != nil {
		return Expression{}, err
	}
	if typ != Boolean || expression.Kind == Property {
		return Expression{}, classified(ErrType, "filter must be a predicate")
	}
	if disabled != nil {
		return Expression{}, disabled
	}
	if state.unsupported {
		return Expression{}, classified(ErrUnsupported, "unsupported operator")
	}
	return expression, nil
}

// Validate rejects unsupported property types, extension operators and CRS policy.
func (o Options) Validate() error {
	if _, err := o.Limits.normalized(); err != nil {
		return err
	}
	if err := o.NumberLimits.Validate(); err != nil {
		return err
	}
	if o.CRSDefinition != (common.CRS{}) {
		if o.CRSDefinition.Validate() != nil || o.CRSDefinition.URI != o.CRS {
			return classified(ErrInvalidOptions, "filter CRS declaration")
		}
	} else if o.CRS != "" && o.CRS != crs84 && o.CRS != crs84h {
		return classified(ErrInvalidOptions, "filter CRS")
	}
	if o.ResolveProperty != nil && o.Properties != nil {
		return classified(ErrInvalidOptions, "queryable declarations conflict")
	}
	for name, typ := range o.Properties {
		if name == "" || len(name) > maxBytes || !utf8.ValidString(name) || !validType(typ) {
			return classified(ErrInvalidOptions, "queryable declaration")
		}
	}
	for i, op := range o.Operators {
		if !knownOperator(op) || slices.Contains(o.Operators[:i], op) {
			return classified(ErrInvalidOptions, "operator declaration")
		}
	}
	if len(o.TextDialect.Functions) > maxNodes {
		return classified(ErrInvalidOptions, "function count")
	}
	for name, signature := range o.TextDialect.Functions {
		if !validFunctionName(name) || !validType(signature.Returns) || len(signature.Parameters) >= maxNodes {
			return classified(ErrInvalidOptions, "function declaration")
		}
		for _, parameter := range signature.Parameters {
			if !validType(parameter) {
				return classified(ErrInvalidOptions, "function parameter declaration")
			}
		}
	}
	return nil
}

// SupportedOperators returns the standard operators enabled by Options, including
// Basic CQL2. Text-only capabilities are configured separately in TextDialect.
func (o Options) SupportedOperators() []Operator {
	ops := []Operator{And, Or, Not, Equal, NotEqual, Less, LessEqual, Greater, GreaterEqual, IsNull}
	for _, op := range o.Operators {
		if !slices.Contains(ops, op) {
			ops = append(ops, op)
		}
	}
	return ops
}

// Defaults returns the finite effective parser limits without changing its receiver.
func (l Limits) Defaults() Limits {
	if l.MaxBytes == 0 {
		l.MaxBytes = maxBytes
	}
	if l.MaxDepth == 0 {
		l.MaxDepth = maxDepth
	}
	if l.MaxNodes == 0 {
		l.MaxNodes = maxNodes
	}
	return l
}

type validation struct {
	options     *Options
	dialect     *TextDialect
	limits      Limits
	nodes       int
	properties  map[string]Type
	unsupported bool
}

func (v *validation) expression(e *Expression, depth int) (Type, error) {
	v.nodes++
	if v.nodes > v.limits.MaxNodes {
		return "", classified(ErrNodeLimit, "expression node count")
	}
	if depth > v.limits.MaxDepth {
		return "", classified(ErrDepthLimit, "expression depth")
	}
	switch e.Kind {
	case Property:
		if v.options.ResolveProperty != nil {
			typ, err := v.resolveProperty(e.Property)
			e.PropertyType = typ
			return typ, err
		}
		typ, ok := v.options.Properties[e.Property]
		if !ok {
			return "", classified(ErrUnknownProperty, "unknown property")
		}
		e.PropertyType = typ
		return typ, nil
	case LiteralKind:
		if e.Literal == nil {
			return "", invalid("literal")
		}
		if e.Literal.Geometry != nil {
			if err := validateGeometry(e.Literal.Geometry, v.options.geometryCRS(), &v.nodes, v.limits, depth); err != nil {
				return "", err
			}
		}
		return e.Literal.Type, nil
	case Operation, Function:
		if e.Kind == Operation && !v.supports(e.Operator) {
			v.unsupported = true
		}
	default:
		return "", invalid("node kind")
	}
	var local [3]Type
	types := local[:]
	if len(e.Args) > len(local) {
		types = make([]Type, len(e.Args))
	}
	types = types[:len(e.Args)]
	for i := range e.Args {
		typ, err := v.expression(&e.Args[i], depth+1)
		if err != nil {
			return "", err
		}
		types[i] = typ
	}
	if e.Kind == Function {
		return v.function(e, types)
	}
	op := e.Operator
	switch {
	case op == And || op == Or:
		if len(types) < 2 {
			return "", invalid("logical arity")
		}
		for i, typ := range types {
			if typ != Boolean || e.Args[i].Kind == Property {
				return "", classified(ErrType, "logical operand")
			}
		}
	case op == Not:
		if len(types) != 1 || types[0] != Boolean || e.Args[0].Kind == Property {
			return "", classified(ErrType, "not operand")
		}
	case op == IsNull:
		if len(types) != 1 {
			return "", invalid("null arity")
		}
	case arithmeticOperator(op):
		arity := 2
		if op == UnaryPlus || op == UnaryMinus {
			arity = 1
		}
		if len(types) != arity || !numeric(types[0]) || (arity == 2 && !numeric(types[1])) {
			return "", classified(ErrType, "arithmetic operands")
		}
		return Number, nil
	case spatialOperator(op):
		if len(types) != 2 || types[0] != GeometryType || types[1] != GeometryType {
			return "", classified(ErrType, "spatial operand")
		}
	case temporalOperator(op):
		if len(types) != 2 || !temporal(types[0]) || !temporal(types[1]) {
			return "", classified(ErrType, "temporal operand")
		}
		// CQL2 7.8.2 Table 6 forbids instant operands for these Allen
		// interval relations, even when a timestamp has equal start/end values.
		if intervalOnlyTemporal(e.Operator) && (types[0] != IntervalType || types[1] != IntervalType) {
			return "", classified(ErrType, "interval operands required")
		}
		if !compatibleTemporal(e.Args[0], types[0], e.Args[1], types[1]) {
			return "", classified(ErrType, "temporal granularity")
		}
	case op == Like || op == ILike:
		if len(types) != 2 || types[0] != String || types[1] != String || e.Args[1].Kind != LiteralKind {
			return "", classified(ErrType, "like operand")
		}
		if err := v.propertyOperands(e.Args); err != nil {
			return "", err
		}
	case op == Between:
		if len(types) != 3 {
			return "", invalid("between arity")
		}
		v.coerceArguments(e.Args, types)
		for _, typ := range types {
			if !numeric(typ) {
				return "", classified(ErrType, "between operand")
			}
		}
		if err := v.propertyOperands(e.Args); err != nil {
			return "", err
		}
	case op == In:
		if len(types) < 2 {
			return "", invalid("empty in list")
		}
		v.coerceArguments(e.Args, types)
		for i := 1; i < len(types); i++ {
			if !comparable(types[0], types[i]) {
				return "", classified(ErrType, "in operand")
			}
		}
		if err := v.propertyOperands(e.Args); err != nil {
			return "", err
		}
	default:
		if len(types) != 2 {
			return "", invalid("comparison arity")
		}
		if v.dialect != nil && v.dialect.CoerceStringLiterals {
			types[1] = v.coerceStringLiteral(e.Args[1], types[1], types[0])
			types[0] = v.coerceStringLiteral(e.Args[0], types[0], types[1])
		}
		if !comparable(types[0], types[1]) {
			return "", classified(ErrType, "comparison operand")
		}
		if err := v.propertyOperands(e.Args); err != nil {
			return "", err
		}
	}
	return Boolean, nil
}

func (o *Options) geometryCRS() common.CRS {
	if o.CRSDefinition != (common.CRS{}) || o.CRS == "" {
		return o.CRSDefinition
	}
	crs, _ := common.CRSByURI(o.CRS)
	return crs
}

func (v *validation) function(e *Expression, types []Type) (Type, error) {
	signature := v.dialect.Functions[string(e.Operator)]
	if len(types) != len(signature.Parameters) {
		return "", classified(ErrType, "function arity")
	}
	for i, want := range signature.Parameters {
		got := types[i]
		if v.dialect.CoerceStringLiterals {
			got = v.coerceStringLiteral(e.Args[i], got, want)
		}
		if got == want || (want == Number && got == Integer) {
			continue
		}
		if want == Integer && got == Number && e.Args[i].Literal != nil {
			value := *e.Args[i].Literal
			if v.options.LexicalNumbers && value.NumberSpelling != "" {
				var err error
				value, err = v.options.NumberLimits.ParseNumberLiteral(value.NumberSpelling)
				if err != nil {
					return "", err
				}
			}
			if integralNumber(value.Number) {
				continue
			}
		}
		return "", classified(ErrType, "function argument type")
	}
	return signature.Returns, nil
}

func (v *validation) coerceArguments(args []Expression, types []Type) {
	if v.dialect != nil && v.dialect.CoerceStringLiterals {
		for i := 1; i < len(args); i++ {
			types[i] = v.coerceStringLiteral(args[i], types[i], types[0])
		}
	}
}

func (v *validation) supports(op Operator) bool {
	switch {
	case op == ILike:
		return v.dialect != nil && v.dialect.ILike
	case op == UnaryPlus || op == UnaryMinus:
		return v.dialect != nil && v.dialect.UnarySigns
	case arithmeticOperator(op):
		return v.dialect != nil && v.dialect.Arithmetic
	default:
		return v.options.supports(op)
	}
}

func (v *validation) resolveProperty(name string) (Type, error) {
	if typ, ok := v.properties[name]; ok {
		return typ, nil
	}
	typ, ok := v.options.ResolveProperty(name)
	if !ok {
		return "", classified(ErrUnknownProperty, "unknown property")
	}
	if !validType(typ) {
		return "", classified(ErrType, "resolved property type")
	}
	if v.properties == nil {
		v.properties = make(map[string]Type)
	}
	v.properties[name] = typ
	return typ, nil
}

func appendLiteralSpans(out []LiteralSpan, e Expression, path []int, spans map[*Literal]LiteralSpan) []LiteralSpan {
	if span, ok := spans[e.Literal]; ok {
		span.Path = slices.Clone(path)
		return append(out, span)
	}
	for i, arg := range e.Args {
		out = appendLiteralSpans(out, arg, append(path, i), spans)
	}
	return out
}

func (v *validation) propertyOperands(args []Expression) error {
	for _, arg := range args {
		if arg.Kind == Operation && !arithmeticOperator(arg.Operator) {
			return classified(ErrType, "scalar operand required")
		}
	}
	if v.options.PropertyComparisons {
		return nil
	}
	if !containsProperty(&args[0]) {
		return classified(ErrType, "first operand must reference a property")
	}
	for i := 1; i < len(args); i++ {
		if containsProperty(&args[i]) {
			return classified(ErrType, "property reference outside first operand")
		}
	}
	return nil
}

func containsProperty(e *Expression) bool {
	if e.Kind == Property {
		return true
	}
	for i := range e.Args {
		if containsProperty(&e.Args[i]) {
			return true
		}
	}
	return false
}

func (o *Options) supports(op Operator) bool {
	if slices.Contains([]Operator{And, Or, Not, Equal, NotEqual, Less, LessEqual, Greater, GreaterEqual, IsNull}, op) {
		return true
	}
	return slices.Contains(o.Operators, op)
}

func arithmeticOperator(op Operator) bool {
	switch op {
	case Add, Subtract, Multiply, Divide, UnaryPlus, UnaryMinus:
		return true
	default:
		return false
	}
}

func validFunctionName(name string) bool {
	_, builtin := textOperator(name)
	return functionIdentifier(name) && strings.ToLower(name) == name && !reservedIdentifier(name) && !builtin && geometryName(name) == ""
}

func reservedIdentifier(name string) bool {
	switch strings.ToLower(name) {
	case "true", "false", "null", "and", "or", "not", "is", "like", "ilike", "between", "in", "date", "timestamp", "interval":
		return true
	default:
		return false
	}
}

func (l Limits) normalized() (Limits, error) {
	l = l.Defaults()
	if l.MaxBytes < 1 || l.MaxBytes > maxBytes || l.MaxDepth < 1 || l.MaxDepth > maxDepth || l.MaxNodes < 1 || l.MaxNodes > maxNodes {
		return Limits{}, classified(ErrInvalidOptions, "parser limits")
	}
	return l, nil
}

func validType(t Type) bool {
	return slices.Contains([]Type{String, Number, Integer, Boolean, Date, Timestamp, GeometryType, IntervalType}, t)
}
func numeric(t Type) bool  { return t == Number || t == Integer }
func temporal(t Type) bool { return t == Date || t == Timestamp || t == IntervalType }
func comparable(a, b Type) bool {
	return (a == b && a != GeometryType && a != IntervalType) || (numeric(a) && numeric(b))
}
func compatibleTemporal(a Expression, at Type, b Expression, bt Type) bool {
	if at == IntervalType && a.Literal != nil {
		at = intervalGranularity(a.Literal.Interval)
	}
	if bt == IntervalType && b.Literal != nil {
		bt = intervalGranularity(b.Literal.Interval)
	}
	return at == bt || at == IntervalType || bt == IntervalType || at == "" || bt == ""
}
func intervalGranularity(i *Interval) Type {
	if i == nil {
		return ""
	}
	if i.Start != nil {
		return i.Start.Type
	}
	if i.End != nil {
		return i.End.Type
	}
	return ""
}
func spatialOperator(op Operator) bool {
	return slices.Contains([]Operator{SIntersects, SEquals, SDisjoint, STouches, SWithin, SOverlaps, SCrosses, SContains}, op)
}
func temporalOperator(op Operator) bool {
	return slices.Contains([]Operator{TAfter, TBefore, TContains, TDisjoint, TDuring, TEquals, TFinishedBy, TFinishes, TIntersects, TMeets, TMetBy, TOverlappedBy, TOverlaps, TStartedBy, TStarts}, op)
}
func intervalOnlyTemporal(op Operator) bool {
	return slices.Contains([]Operator{TContains, TDuring, TFinishedBy, TFinishes, TMeets, TMetBy, TOverlappedBy, TOverlaps, TStartedBy, TStarts}, op)
}
func knownOperator(op Operator) bool {
	return spatialOperator(op) || temporalOperator(op) || slices.Contains([]Operator{And, Or, Not, Equal, NotEqual, Less, LessEqual, Greater, GreaterEqual, IsNull, Like, Between, In}, op)
}
func literal(value Literal) Expression { return Expression{Kind: LiteralKind, Literal: &value} }
func operation(op Operator, args ...Expression) Expression {
	return Expression{Kind: Operation, Operator: op, Args: args}
}
func invalid(reason string) error { return classified(ErrSyntax, reason) }

func classified(category error, reason string) error {
	return &filterError{category: category, reason: reason}
}

type filterError struct {
	category error
	reason   string
}

func (e *filterError) Error() string        { return ErrInvalid.Error() + ": " + e.reason }
func (e *filterError) Unwrap() error        { return ErrInvalid }
func (e *filterError) Is(target error) bool { return target == e.category }
