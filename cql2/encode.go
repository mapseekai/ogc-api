package cql2

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mapseekai/ogc-api/common"
)

const (
	orPrecedence = iota + 1
	andPrecedence
	notPrecedence
	predicatePrecedence
	sumPrecedence
	productPrecedence
	unaryPrecedence
	atomPrecedence
)

// EncodeText writes a canonical CQL2 Text predicate under the target options.
// It checks the tree and emitted text against Limits and retains neither input.
// Supply the target property types through Properties or ResolveProperty. A
// populated PropertyType must agree with the target. Errors return empty text.
func EncodeText(expression Expression, options Options) (string, error) {
	limits, err := options.Limits.normalized()
	if err != nil {
		return "", err
	}
	e := textEncoder{options: &options, limits: limits}
	e.expression(expression, 1, orPrecedence)
	if e.err != nil {
		return "", e.err
	}
	text := e.output.String()
	options.TextDialect.CoerceStringLiterals = false
	options.PreserveNumberSpelling = false
	parsed, err := parse(text, Text, &options, nil)
	if err != nil {
		return "", err
	}
	if len(e.propertyTypes) != 0 && !matchingPropertyTypes(parsed, e.propertyTypes) {
		return "", classified(ErrType, "target property type differs")
	}
	return text, nil
}

type textEncoder struct {
	options       *Options
	limits        Limits
	output        strings.Builder
	nodes         int
	err           error
	propertyTypes map[string]Type
}

func (e *textEncoder) expression(node Expression, depth, minimum int) {
	if !e.enter(depth) {
		return
	}
	switch node.Kind {
	case Property:
		if node.Literal != nil || node.Operator != "" || len(node.Args) != 0 || node.Property == "" {
			e.err = invalid("property node")
			return
		}
		e.property(node)
	case LiteralKind:
		if node.Property != "" || node.PropertyType != "" || node.Operator != "" || len(node.Args) != 0 || node.Literal == nil {
			e.err = invalid("literal node")
			return
		}
		e.literal(*node.Literal, depth)
	case Operation, Function:
		if node.Property != "" || node.PropertyType != "" || node.Literal != nil {
			e.err = invalid("operation node")
			return
		}
		e.operation(node, depth, minimum)
	default:
		e.err = invalid("node kind")
	}
}

func (e *textEncoder) property(node Expression) {
	if len(node.Property) > e.remaining() {
		e.err = classified(ErrByteLimit, "encoded property size")
		return
	}
	if node.PropertyType != "" {
		if !validType(node.PropertyType) || (e.propertyTypes[node.Property] != "" && e.propertyTypes[node.Property] != node.PropertyType) {
			e.err = classified(ErrType, "property type declaration")
			return
		}
		if e.propertyTypes == nil {
			e.propertyTypes = make(map[string]Type)
		}
		e.propertyTypes[node.Property] = node.PropertyType
	}
	if !e.options.AlwaysQuotePropertyNames && validIdentifier(node.Property) && !reservedIdentifier(node.Property) {
		e.write(node.Property)
		return
	}
	e.quoted(node.Property, '"')
}

func (e *textEncoder) operation(node Expression, depth, minimum int) {
	op, args := node.Operator, node.Args
	if node.Kind == Function {
		name := string(op)
		if !validFunctionName(name) {
			e.err = invalid("function name")
			return
		}
		if _, ok := e.options.TextDialect.Functions[name]; !ok {
			e.err = classified(ErrUnsupported, "undeclared function")
			return
		}
		e.call(name, args, depth)
		return
	}
	if !validArity(op, len(args)) {
		e.err = invalid("operator or arity")
		return
	}
	precedence := textPrecedence(op)
	group := precedence < minimum || e.options.ExplicitLogicalGrouping && depth > 1 && precedence <= notPrecedence
	if group {
		e.write("(")
	}
	childDepth := depth + 1
	switch op {
	case And, Or:
		for i, arg := range args {
			if i != 0 {
				e.write(" " + strings.ToUpper(string(op)) + " ")
			}
			e.expression(arg, childDepth, precedence)
			if e.err != nil {
				return
			}
		}
	case Not:
		e.write("NOT ")
		e.expression(args[0], childDepth, notPrecedence)
	case IsNull:
		e.expression(args[0], childDepth, predicatePrecedence)
		e.write(" IS NULL")
	case Between:
		e.expression(args[0], childDepth, sumPrecedence)
		e.write(" BETWEEN ")
		e.expression(args[1], childDepth, sumPrecedence)
		e.write(" AND ")
		e.expression(args[2], childDepth, sumPrecedence)
	case In:
		e.expression(args[0], childDepth, sumPrecedence)
		e.write(" IN")
		e.call(" ", args[1:], depth)
	case Add, Subtract, Multiply, Divide:
		e.expression(args[0], childDepth, precedence)
		e.write(" " + string(op) + " ")
		e.expression(args[1], childDepth, precedence+1)
	case UnaryPlus, UnaryMinus:
		e.write(string(op)[:1] + " ")
		e.expression(args[0], childDepth, unaryPrecedence)
	default:
		if spatialOperator(op) || temporalOperator(op) {
			e.call(strings.ToUpper(string(op)), args, depth)
			break
		}
		e.expression(args[0], childDepth, sumPrecedence)
		e.write(" " + strings.ToUpper(string(op)) + " ")
		e.expression(args[1], childDepth, sumPrecedence)
	}
	if group {
		e.write(")")
	}
}

func (e *textEncoder) call(name string, args []Expression, depth int) {
	e.write(name)
	e.write("(")
	for i, arg := range args {
		if i != 0 {
			e.write(", ")
		}
		e.expression(arg, depth+1, sumPrecedence)
		if e.err != nil {
			return
		}
	}
	e.write(")")
}

func (e *textEncoder) literal(value Literal, depth int) {
	if !validLiteralFields(value) {
		e.err = invalid("literal fields")
		return
	}
	switch value.Type {
	case String:
		e.quoted(value.Text, '\'')
	case Number:
		if value.NumberSpelling == "" || (!e.options.PreserveNumberSpelling && !e.options.LexicalNumbers) {
			e.number(value.Number, e.options.NumberLimits)
			return
		}
		if e.options.LexicalNumbers {
			original, err := e.options.NumberLimits.ParseNumberSpelling(value.NumberSpelling)
			if err != nil {
				e.err = err
				return
			}
			if original.Number == value.Number {
				e.write(value.NumberSpelling)
				return
			}
		}
		original, err := e.options.NumberLimits.ParseNumberLiteral(value.NumberSpelling)
		if err != nil && !e.options.LexicalNumbers {
			e.err = err
			return
		}
		if err != nil || original.Number != value.Number {
			e.err = classified(ErrType, "numeric spelling disagrees with value")
			return
		}
		e.write(value.NumberSpelling)
	case Boolean:
		if value.Boolean {
			e.write("TRUE")
		} else {
			e.write("FALSE")
		}
	case Date, Timestamp:
		e.write(strings.ToUpper(string(value.Type)) + "(")
		e.quoted(value.Text, '\'')
		e.write(")")
	case IntervalType:
		e.write("INTERVAL(")
		e.endpoint(value.Interval.Start)
		e.write(", ")
		e.endpoint(value.Interval.End)
		e.write(")")
	case GeometryType:
		e.geometry(value.Geometry, depth+1)
	default:
		e.err = classified(ErrUnrepresentable, "literal type")
	}
}

func (e *textEncoder) endpoint(value *Literal) {
	if e.err != nil {
		return
	}
	if value == nil {
		e.write("'..'")
		return
	}
	if (value.Type != Date && value.Type != Timestamp) || !validLiteralFields(*value) {
		e.err = invalid("interval endpoint fields")
		return
	}
	// An AST date containing '..' or a timestamp containing a date would
	// otherwise be read back as an open endpoint or a different type.
	if _, err := instantLiteral(value.Type, value.Text); err != nil {
		e.err = err
		return
	}
	e.quoted(value.Text, '\'')
}

func (e *textEncoder) geometry(g *Geometry, depth int) int {
	if !e.enter(depth) {
		return 0
	}
	if len(g.Envelope) != 0 {
		e.err = classified(ErrUnrepresentable, "geometry envelope")
		return 0
	}
	if g.Type == "" || len(g.Type) > len("GeometryCollection") || geometryName(g.Type) != g.Type {
		e.err = invalid("geometry type")
		return 0
	}
	e.write(strings.ToUpper(g.Type) + "(")
	var dimension int
	switch g.Type {
	case "BBox":
		if (len(g.Bounds) != 4 && len(g.Bounds) != 6) || len(g.Geometries) != 0 || hasCoordinates(g.Coordinates) {
			e.err = invalid("bbox structure")
			return 0
		}
		dimension = len(g.Bounds) / 2
		e.numbers(g.Bounds, ", ")
	case "GeometryCollection":
		if len(g.Bounds) != 0 || hasCoordinates(g.Coordinates) || len(g.Geometries) < 2 {
			e.err = invalid("geometry collection structure")
			return 0
		}
		for i, child := range g.Geometries {
			if child.Type == "GeometryCollection" || child.Type == "BBox" {
				e.err = invalid("geometry collection member type")
				return 0
			}
			if i != 0 {
				e.write(", ")
			}
			dimension = e.geometry(&child, depth+1)
			if e.err != nil {
				return 0
			}
		}
	default:
		if len(g.Bounds) != 0 || len(g.Geometries) != 0 {
			e.err = invalid("geometry structure")
			return 0
		}
		level, _ := geometryLevel(g.Type)
		dimension = e.coordinates(g.Coordinates, level, depth+1, g.Type == "MultiPoint")
	}
	if e.err != nil {
		return 0
	}
	crs := geometryCRS(e.options.geometryCRS(), dimension)
	if (g.CRS != "" && g.CRS != crs.URI) || (g.CRSDefinition != (common.CRS{}) && g.CRSDefinition != crs) {
		e.err = classified(ErrUnrepresentable, "geometry CRS differs from the target")
		return 0
	}
	e.write(")")
	return dimension
}

func (e *textEncoder) coordinates(c Coordinates, level, depth int, multiPoint bool) int {
	if !e.enter(depth) {
		return 0
	}
	if level == 0 {
		if len(c.Children) != 0 || (len(c.Position) != 2 && len(c.Position) != 3) {
			e.err = invalid("coordinate position")
			return 0
		}
		e.numbers(c.Position, " ")
		return len(c.Position)
	}
	if len(c.Position) != 0 || len(c.Children) == 0 {
		e.err = invalid("coordinate nesting")
		return 0
	}
	var dimension int
	parenthesize := level > 1 || multiPoint
	for i, child := range c.Children {
		if i != 0 {
			e.write(", ")
		}
		if parenthesize {
			e.write("(")
		}
		dimension = e.coordinates(child, level-1, depth+1, false)
		if e.err != nil {
			return 0
		}
		if parenthesize {
			e.write(")")
		}
	}
	return dimension
}

func (e *textEncoder) numbers(numbers []json.Number, separator string) {
	for i, n := range numbers {
		if i != 0 {
			e.write(separator)
		}
		e.number(n, NumberLimits{})
		if e.err != nil {
			return
		}
	}
}

func (e *textEncoder) number(n json.Number, limits NumberLimits) {
	if e.err != nil {
		return
	}
	wire, err := numberForText(string(n), limits)
	if err != nil {
		e.err = err
		return
	}
	e.write(wire)
}

func (e *textEncoder) quoted(text string, quote byte) {
	if e.err != nil {
		return
	}
	if len(text) > e.remaining()-2 {
		e.err = classified(ErrByteLimit, "encoded quoted value size")
		return
	}
	if !utf8.ValidString(text) {
		e.err = classified(ErrEncoding, "quoted value encoding")
		return
	}
	e.write(string(quote))
	start := 0
	for i := range len(text) {
		c := text[i]
		if c == 0 {
			e.err = classified(ErrUnrepresentable, "quoted value contains NUL")
			return
		}
		var escape string
		if c == quote {
			escape = string(quote) + string(quote)
		} else if quote == '\'' && !e.options.TextDialect.LiteralBackslashes {
			escape = encodeCharacterEscape(c)
		}
		if escape != "" {
			e.write(text[start:i])
			e.write(escape)
			if e.err != nil {
				return
			}
			start = i + 1
		}
	}
	e.write(text[start:])
	e.write(string(quote))
}

func (e *textEncoder) enter(depth int) bool {
	if e.err != nil {
		return false
	}
	if depth > e.limits.MaxDepth {
		e.err = classified(ErrDepthLimit, "encoding depth")
		return false
	}
	e.nodes++
	if e.nodes > e.limits.MaxNodes {
		e.err = classified(ErrNodeLimit, "encoding node count")
		return false
	}
	return true
}

func (e *textEncoder) remaining() int { return e.limits.MaxBytes - e.output.Len() }

func (e *textEncoder) write(text string) {
	if e.err != nil {
		return
	}
	if len(text) > e.remaining() {
		e.err = classified(ErrByteLimit, "encoded output size")
		return
	}
	e.output.WriteString(text)
}

func matchingPropertyTypes(node Expression, types map[string]Type) bool {
	if want, ok := types[node.Property]; node.Kind == Property && ok && node.PropertyType != want {
		return false
	}
	for _, child := range node.Args {
		if !matchingPropertyTypes(child, types) {
			return false
		}
	}
	return true
}

func textPrecedence(op Operator) int {
	switch op {
	case Or:
		return orPrecedence
	case And:
		return andPrecedence
	case Not:
		return notPrecedence
	case Add, Subtract:
		return sumPrecedence
	case Multiply, Divide:
		return productPrecedence
	case UnaryPlus, UnaryMinus:
		return unaryPrecedence
	default:
		if spatialOperator(op) || temporalOperator(op) {
			return atomPrecedence
		}
		return predicatePrecedence
	}
}

func validArity(op Operator, n int) bool {
	switch op {
	case And, Or, In:
		return n >= 2
	case Not, IsNull, UnaryPlus, UnaryMinus:
		return n == 1
	case Between:
		return n == 3
	default:
		return n == 2 && (knownOperator(op) || arithmeticOperator(op) || op == ILike)
	}
}

func validLiteralFields(value Literal) bool {
	return (value.Text == "" || value.Type == String || value.Type == Date || value.Type == Timestamp) &&
		(value.Number == "" && value.NumberSpelling == "" || value.Type == Number) && (!value.Boolean || value.Type == Boolean) &&
		(value.Geometry != nil) == (value.Type == GeometryType) && (value.Interval != nil) == (value.Type == IntervalType)
}

func hasCoordinates(c Coordinates) bool { return len(c.Position) != 0 || len(c.Children) != 0 }

func encodeCharacterEscape(c byte) string {
	switch c {
	case '\\':
		return `\\`
	case '\a':
		return `\a`
	case '\b':
		return `\b`
	case '\t':
		return `\t`
	case '\n':
		return `\n`
	case '\v':
		return `\v`
	case '\f':
		return `\f`
	case '\r':
		return `\r`
	default:
		return ""
	}
}

func numberForText(raw string, limits NumberLimits) (string, error) {
	value, err := limits.ParseNumberLiteral(raw)
	if errors.Is(err, ErrSyntax) || errors.Is(err, ErrInvalidOptions) {
		return "", err
	}
	limits = limits.defaults()
	// Normalization emits at most 64 plain digits plus a sign, or inserts
	// a dot, "e", exponent sign and up to ten exponent digits.
	if len(raw) > max(65, limits.MaxBytes+13) {
		return "", classified(ErrByteLimit, "numeric literal length")
	}
	if err == nil {
		raw = string(value.Number)
	}
	mantissa, exp, scientific := strings.Cut(raw, "e")
	exponent := 0
	if scientific {
		var exponentErr error
		exponent, exponentErr = strconv.Atoi(exp)
		maxScale := limits.MaxExponent + limits.MaxBytes
		if exponentErr != nil || exponent < -maxScale || exponent > maxScale {
			return "", classified(ErrUnrepresentable, "numeric scale")
		}
	}
	if err == nil && len(raw) <= limits.MaxBytes && exponent >= -limits.MaxExponent && exponent <= limits.MaxExponent {
		return raw, nil
	}
	// A compact input can normalize past a wire limit (10e1024 or 1e60).
	// Search for an equivalent spelling with a bounded decimal-point shift.
	sign := ""
	if strings.HasPrefix(mantissa, "-") {
		sign, mantissa = "-", mantissa[1:]
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := whole + fraction
	point := len(whole) + exponent
	trimmed := strings.TrimLeft(digits, "0")
	point -= len(digits) - len(trimmed)
	digits = strings.TrimRight(trimmed, "0")
	low, high := point-limits.MaxExponent, point+limits.MaxExponent
	clamp := func(p int) int { return max(low, min(p, high)) }
	integerPoint := clamp(len(digits))
	fractionalPoint := clamp(max(0, min(point, len(digits)-1)))
	shortest := ""
	for _, at := range []int{integerPoint, fractionalPoint, point} {
		// Skip expansions that cannot fit or beat the current spelling.
		budget := limits.MaxBytes - len(sign)
		if shortest != "" {
			budget = min(budget, len(shortest)-1)
		}
		if at > budget || at <= 0 && 1-at+len(digits) > budget {
			continue
		}
		var candidate string
		switch {
		case at <= 0:
			candidate = "." + strings.Repeat("0", -at) + digits
		case at >= len(digits):
			candidate = digits + strings.Repeat("0", at-len(digits))
		default:
			candidate = digits[:at] + "." + digits[at:]
		}
		if at != point {
			candidate += "e" + strconv.Itoa(point-at)
		}
		if shortest == "" || len(candidate) < len(shortest) {
			shortest = candidate
		}
	}
	wire := sign + shortest
	if candidate, candidateErr := limits.ParseNumberLiteral(wire); candidateErr == nil && string(candidate.Number) == raw {
		return wire, nil
	}
	if errors.Is(err, ErrByteLimit) && !scientific {
		return "", err
	}
	return "", classified(ErrUnrepresentable, "numeric literal")
}
