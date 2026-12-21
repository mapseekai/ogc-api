package cql2

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type textParser struct {
	quotedPropertyNames bool
	preserveNumbers     bool
	dialect             TextDialect
	input               string
	position            int
	token               token
	err                 error
	unsupported         error
	limits              Limits
	nodes               int
	spans               map[*Literal]LiteralSpan
	previousEnd         int
}

type token struct {
	kind  byte
	text  string
	start int
}

func parseText(input string, limits Limits, options *Options, spans map[*Literal]LiteralSpan) (Expression, error, error) {
	p := textParser{
		quotedPropertyNames: options.QuotedPropertyNames,
		preserveNumbers:     options.PreserveNumberSpelling,
		dialect:             options.TextDialect, input: input, limits: limits, spans: spans,
	}
	p.advance()
	expression := p.boolean(1, Or)
	if p.err != nil {
		return Expression{}, nil, p.err
	}
	if p.token.kind != 0 {
		return Expression{}, nil, invalid("trailing text")
	}
	return expression, p.unsupported, nil
}

func (p *textParser) boolean(depth int, level Operator) Expression {
	if !p.enter(depth) {
		return Expression{}
	}
	next := func() Expression { return p.primary(depth + 1) }
	if level == Or {
		next = func() Expression { return p.boolean(depth+1, And) }
	}
	left := next()
	var args []Expression
	for p.keyword(string(level)) && p.err == nil {
		p.advance()
		if args == nil {
			args = append(args, left)
		}
		args = append(args, next())
	}
	if args != nil {
		return p.node(operation(level, args...))
	}
	return left
}

func (p *textParser) primary(depth int) Expression {
	if !p.enter(depth) {
		return Expression{}
	}
	if p.keyword("NOT") {
		p.advance()
		return p.node(operation(Not, p.primary(depth+1)))
	}
	return p.nullSuffix(p.predicate(depth), depth)
}

func (p *textParser) predicate(depth int) Expression {
	left := p.scalar(depth+1, 1, true)
	if p.err != nil {
		return Expression{}
	}
	if p.token.kind == 'o' {
		op := comparisonOperator(p.token.text)
		p.advance()
		return p.node(operation(op, left, p.scalar(depth+1, 1, false)))
	}
	negate := p.keyword("NOT")
	if negate {
		p.advance()
	}
	var result Expression
	switch {
	case p.keyword("LIKE"):
		p.advance()
		result = p.node(operation(Like, left, p.scalar(depth+1, 1, false)))
	case p.keyword("ILIKE"):
		p.advance()
		result = p.node(operation(ILike, left, p.scalar(depth+1, 1, false)))
	case p.keyword("BETWEEN"):
		p.advance()
		lower := p.scalar(depth+1, 1, false)
		p.expectKeyword("AND")
		result = p.node(operation(Between, left, lower, p.scalar(depth+1, 1, false)))
	case p.keyword("IN"):
		p.advance()
		p.expect('(')
		args := []Expression{left, p.scalar(depth+1, 1, false)}
		for p.take(',') && p.err == nil {
			args = append(args, p.scalar(depth+1, 1, false))
		}
		p.expect(')')
		result = p.node(operation(In, args...))
	default:
		if negate {
			p.fail("NOT predicate")
		}
		return left
	}
	if negate {
		return p.node(operation(Not, result))
	}
	return result
}

// A null operand may itself be a boolean predicate, with or without parentheses.
// Consume repeated suffixes iteratively after the complete predicate; applying
// them inside scalar operand parsing would turn n=1 IS NULL into n=(1 IS NULL).
func (p *textParser) nullSuffix(value Expression, depth int) Expression {
	for p.err == nil && p.keyword("IS") {
		depth++
		if !p.enter(depth) {
			return Expression{}
		}
		p.advance()
		negate := p.keyword("NOT")
		if negate {
			p.advance()
		}
		p.expectKeyword("NULL")
		if p.err != nil {
			return Expression{}
		}
		value = p.node(operation(IsNull, value))
		if negate {
			depth++
			if !p.enter(depth) {
				return Expression{}
			}
			value = p.node(operation(Not, value))
		}
	}
	return value
}

func (p *textParser) scalar(depth, minimum int, predicatePosition bool) Expression {
	left := p.operand(depth, predicatePosition)
	for p.err == nil {
		kind := p.token.kind
		if kind == 'n' {
			kind = p.token.text[0]
		}
		op, precedence := binaryArithmetic(kind)
		if precedence < minimum {
			break
		}
		if p.token.kind == 'n' {
			// The sign belongs to a binary operator when a left operand already
			// exists. Leave the unsigned part available as the next literal.
			p.token.start++
			p.token.text = p.token.text[1:]
		} else {
			p.advance()
		}
		left = p.node(operation(op, left, p.scalar(depth+1, precedence+1, false)))
	}
	return left
}

func (p *textParser) operand(depth int, predicatePosition bool) Expression {
	if !p.enter(depth) {
		return Expression{}
	}
	current := p.token
	p.advance()
	switch current.kind {
	case '(':
		e := p.boolean(depth, Or)
		p.expect(')')
		if !p.dialect.Arithmetic && !p.dialect.UnarySigns && p.unsupported == nil && p.err == nil && !p.predicateGroup(e, predicatePosition) {
			p.unsupported = classified(ErrUnsupported, "scalar grouping")
		}
		return e
	case '+', '-':
		op := UnaryPlus
		if current.kind == '-' {
			op = UnaryMinus
		}
		return p.node(operation(op, p.operand(depth+1, false)))
	case 's':
		return p.literal(Literal{Type: String, Text: current.text}, current.start)
	case 'n':
		value, err := scalarNumber(current.text, p.preserveNumbers)
		if err != nil {
			p.err = err
		}
		return p.literal(value, current.start)
	case 'q':
		return p.node(Expression{Kind: Property, Property: current.text})
	case 'i':
		switch strings.ToUpper(current.text) {
		case "TRUE", "FALSE":
			return p.literal(Literal{Type: Boolean, Boolean: strings.EqualFold(current.text, "TRUE")}, current.start)
		case "NULL":
			p.fail("unexpected literal")
			return Expression{}
		}
		z := false
		if geometryName(current.text) != "" && p.keyword("Z") {
			z = true
			p.advance()
		}
		if p.token.kind != '(' {
			return p.node(Expression{Kind: Property, Property: current.text})
		}
		p.advance()
		switch strings.ToUpper(current.text) {
		case "DATE", "TIMESTAMP":
			if p.token.kind != 's' {
				p.fail("instant literal")
				return Expression{}
			}
			typ := Date
			if strings.EqualFold(current.text, "TIMESTAMP") {
				typ = Timestamp
			}
			value, err := instantLiteral(typ, p.token.text)
			if err != nil {
				p.err = err
			}
			p.advance()
			p.expect(')')
			return p.literal(value, current.start)
		case "INTERVAL":
			start := p.endpoint()
			p.expect(',')
			end := p.endpoint()
			p.expect(')')
			value, err := intervalLiteral(start, end)
			if err != nil {
				p.err = err
			}
			return p.literal(value, current.start)
		case "POINT", "LINESTRING", "POLYGON", "MULTIPOINT", "MULTILINESTRING", "MULTIPOLYGON", "GEOMETRYCOLLECTION", "BBOX":
			geometry := p.geometry(current.text, depth+1, z)
			return p.literal(Literal{Type: GeometryType, Geometry: &geometry}, current.start)
		default:
			op, ok := textOperator(current.text)
			kind := Operation
			if !ok {
				name := strings.ToLower(current.text)
				if _, declared := p.dialect.Functions[name]; !declared || !functionIdentifier(current.text) {
					p.fail("unknown function")
					return Expression{}
				}
				op, kind = Operator(name), Function
			}
			var args []Expression
			if p.token.kind != ')' {
				args = append(args, p.scalar(depth+1, 1, kind == Function))
				for p.take(',') && p.err == nil {
					args = append(args, p.scalar(depth+1, 1, kind == Function))
				}
			}
			p.expect(')')
			return p.node(Expression{Kind: kind, Operator: op, Args: args})
		}
	default:
		p.fail("expected operand")
		return Expression{}
	}
}

func functionIdentifier(name string) bool {
	if name == "" || len(name) > maxFunctionNameBytes {
		return false
	}
	for i := range len(name) {
		c := name[i]
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		digit := c >= '0' && c <= '9'
		if c != '_' && !letter && (i == 0 || !digit) {
			return false
		}
	}
	return true
}

func (p *textParser) predicateGroup(e Expression, predicatePosition bool) bool {
	if !predicatePosition {
		return false
	}
	switch p.token.kind {
	case 0, ')', ',':
	case 'i':
		if !p.keyword("AND") && !p.keyword("OR") && !p.keyword("IS") {
			return false
		}
	default:
		return false
	}
	return (e.Kind == Operation && !arithmeticOperator(e.Operator)) ||
		(e.Kind == Function && p.dialect.Functions[string(e.Operator)].Returns == Boolean) ||
		(e.Literal != nil && e.Literal.Type == Boolean)
}

func (p *textParser) literal(value Literal, start int) Expression {
	e := p.node(literal(value))
	if p.spans != nil && p.err == nil {
		p.spans[e.Literal] = LiteralSpan{Start: start, End: p.previousEnd}
	}
	return e
}

func (p *textParser) endpoint() *Literal {
	if p.token.kind != 's' {
		p.fail("literal interval endpoint")
		return nil
	}
	value, err := intervalEndpoint(p.token.text)
	if err != nil {
		p.err = err
	}
	p.advance()
	return value
}

func (p *textParser) enter(depth int) bool {
	if p.err != nil {
		return false
	}
	if depth > p.limits.MaxDepth {
		p.err = classified(ErrDepthLimit, "text nesting")
		return false
	}
	return true
}

func (p *textParser) node(e Expression) Expression {
	p.nodes++
	if p.nodes > p.limits.MaxNodes && p.err == nil {
		p.err = classified(ErrNodeLimit, "text node count")
	}
	return e
}

func (p *textParser) advance() {
	if p.err != nil {
		return
	}
	if p.spans != nil {
		p.previousEnd = p.position
	}
	for p.position < len(p.input) {
		r, size := utf8.DecodeRuneInString(p.input[p.position:])
		if !unicode.IsSpace(r) {
			break
		}
		p.position += size
	}
	start := p.position
	p.token = token{start: start}
	if start == len(p.input) {
		return
	}
	c := p.input[start]
	p.position++
	switch c {
	case '(', ')', ',', '*', '/':
		p.token.kind = c
	case '=', '<', '>':
		if p.position < len(p.input) && ((c == '<' && (p.input[p.position] == '>' || p.input[p.position] == '=')) || (c == '>' && p.input[p.position] == '=')) {
			p.position++
		}
		p.token = token{kind: 'o', text: p.input[start:p.position], start: start}
	case '\'', '"':
		var result strings.Builder
		closed := false
		for p.position < len(p.input) {
			b := p.input[p.position]
			p.position++
			if b == c {
				if p.position < len(p.input) && p.input[p.position] == c {
					result.WriteByte(c)
					p.position++
					continue
				}
				closed = true
				break
			}
			if b == '\\' && c == '\'' && !p.dialect.LiteralBackslashes {
				if p.position == len(p.input) {
					p.fail("unterminated escape")
					return
				}
				escaped, ok := characterEscape(p.input[p.position])
				if !ok {
					p.fail("unsupported character escape")
					return
				}
				result.WriteByte(escaped)
				p.position++
				continue
			}
			if b == 0 {
				p.err = classified(ErrEncoding, "string encoding")
				return
			}
			result.WriteByte(b)
		}
		if !closed {
			p.fail("unterminated quoted value")
			return
		}
		kind := byte('s')
		if c == '"' {
			kind = 'q'
			if result.Len() == 0 {
				p.fail("property identifier")
				return
			}
			if !p.quotedPropertyNames && !validIdentifier(result.String()) && p.unsupported == nil {
				p.unsupported = classified(ErrUnsupported, "quoted property name")
			}
		}
		p.token = token{kind: kind, text: result.String(), start: start}
	default:
		if c == '+' || c == '-' {
			if p.position == len(p.input) || !numberStart(p.input[p.position]) {
				p.token.kind = c
				return
			}
		}
		if c == '+' || c == '-' || numberStart(c) {
			for p.position < len(p.input) {
				x := p.input[p.position]
				if (x >= '0' && x <= '9') || x == '.' || x == 'e' || x == 'E' || ((x == '+' || x == '-') && (p.input[p.position-1] == 'e' || p.input[p.position-1] == 'E')) {
					p.position++
					continue
				}
				break
			}
			p.token = token{kind: 'n', text: p.input[start:p.position], start: start}
			return
		}
		r, size := utf8.DecodeRuneInString(p.input[start:])
		if !identifierStart(r) {
			p.fail("unexpected character")
			return
		}
		p.position = start + size
		for p.position < len(p.input) {
			r, size = utf8.DecodeRuneInString(p.input[p.position:])
			if !identifierPart(r) {
				break
			}
			p.position += size
		}
		p.token = token{kind: 'i', text: strings.Clone(p.input[start:p.position]), start: start}
	}
}

func numberStart(c byte) bool { return c == '.' || (c >= '0' && c <= '9') }

func binaryArithmetic(c byte) (Operator, int) {
	switch c {
	case '+':
		return Add, 1
	case '-':
		return Subtract, 1
	case '*':
		return Multiply, 2
	case '/':
		return Divide, 2
	default:
		return "", 0
	}
}

func (p *textParser) keyword(word string) bool {
	return p.token.kind == 'i' && strings.EqualFold(p.token.text, word)
}
func (p *textParser) take(kind byte) bool {
	if p.err != nil || p.token.kind != kind {
		return false
	}
	p.advance()
	return true
}
func (p *textParser) expect(kind byte) {
	if !p.take(kind) {
		p.fail("expected delimiter")
	}
}
func (p *textParser) expectKeyword(word string) {
	if !p.keyword(word) {
		p.fail("expected keyword")
		return
	}
	p.advance()
}
func (p *textParser) fail(reason string) {
	if p.err == nil {
		p.err = invalid(reason)
	}
}
func textOperator(name string) (Operator, bool) {
	for _, op := range []Operator{SIntersects, SEquals, SDisjoint, STouches, SWithin, SOverlaps, SCrosses, SContains, TAfter, TBefore, TContains, TDisjoint, TDuring, TEquals, TFinishedBy, TFinishes, TIntersects, TMeets, TMetBy, TOverlappedBy, TOverlaps, TStartedBy, TStarts} {
		if strings.EqualFold(name, string(op)) {
			return op, true
		}
	}
	return "", false
}
func validIdentifier(name string) bool {
	first := true
	for _, r := range name {
		if first {
			if !identifierStart(r) {
				return false
			}
			first = false
		} else if !identifierPart(r) {
			return false
		}
	}
	return !first
}
func identifierStart(r rune) bool {
	return r == ':' || r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= 0xC0 && r <= 0xD6) || (r >= 0xD8 && r <= 0xF6) || (r >= 0xF8 && r <= 0x2FF) || (r >= 0x370 && r <= 0x37D) || (r >= 0x37F && r <= 0x1FFE) || (r >= 0x200C && r <= 0x200D) || (r >= 0x2070 && r <= 0x218F) || (r >= 0x2C00 && r <= 0x2FEF) || (r >= 0x3001 && r <= 0xD7FF) || (r >= 0xF900 && r <= 0xFDCF) || (r >= 0xFDF0 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0xEFFFF)
}
func identifierPart(r rune) bool {
	return identifierStart(r) || r == '.' || (r >= '0' && r <= '9') || (r >= 0x300 && r <= 0x36F) || (r >= 0x203F && r <= 0x2040)
}

func comparisonOperator(text string) Operator {
	switch text {
	case "<>":
		return NotEqual
	case "<":
		return Less
	case "<=":
		return LessEqual
	case ">":
		return Greater
	case ">=":
		return GreaterEqual
	default:
		return Equal // The lexer only emits these six comparison tokens.
	}
}

// CQL2 Text /req/cql2-text/escaping defines these control escapes. A
// literal backslash is escaped too; decoded output is never unescaped again.
func characterEscape(c byte) (byte, bool) {
	switch c {
	case '\\', '\'':
		return c, true
	case 'a':
		return '\a', true
	case 'b':
		return '\b', true
	case 't':
		return '\t', true
	case 'n':
		return '\n', true
	case 'v':
		return '\v', true
	case 'f':
		return '\f', true
	case 'r':
		return '\r', true
	default:
		return 0, false
	}
}
