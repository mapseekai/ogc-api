package cql2

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// NumberLimits bounds a scalar number's wire spelling before normalization.
// MaxBytes includes any sign, decimal point and exponent. MaxExponent bounds
// the absolute value of the explicit exponent, including on a zero mantissa.
// Zero fields default independently to 1024. The maximum values are 65536
// bytes and an exponent magnitude of 1,000,000,000.
type NumberLimits struct {
	MaxBytes    int
	MaxExponent int
}

// Validate rejects negative limits and values above the supported maxima.
func (l NumberLimits) Validate() error {
	// Leave room for decimal point shifts in 32-bit int arithmetic.
	if l.MaxBytes < 0 || l.MaxBytes > maxBytes || l.MaxExponent < 0 || l.MaxExponent > 1_000_000_000 {
		return classified(ErrInvalidOptions, "numeric limits")
	}
	return nil
}

func (l NumberLimits) defaults() NumberLimits {
	if l.MaxBytes == 0 {
		l.MaxBytes = 1024
	}
	if l.MaxExponent == 0 {
		l.MaxExponent = 1024
	}
	return l
}

// ParseNumberLiteral returns an owned, exact decimal literal for a signed or
// unsigned number without surrounding whitespace. The input is limited to 1024
// bytes and an explicit exponent between -1024 and 1024. Large scales use
// scientific notation to keep the normalized value bounded.
func ParseNumberLiteral(raw string) (Literal, error) {
	return NumberLimits{}.ParseNumberLiteral(raw)
}

// ParseNumberLiteral parses one exact number under l. The owned result uses
// the same compact normalization as the package function. Its length and
// exponent may exceed the wire limits when the decimal point moves.
func (l NumberLimits) ParseNumberLiteral(raw string) (Literal, error) {
	l = l.defaults()
	if err := l.checkNumberInput(raw); err != nil {
		return Literal{}, err
	}
	sign, mantissa, expText := splitNumber(raw)
	exponent := 0
	if expText != "" {
		var err error
		exponent, err = strconv.Atoi(expText[1:])
		if err != nil {
			return Literal{}, invalid("numeric exponent")
		}
		if exponent < -l.MaxExponent || exponent > l.MaxExponent {
			return Literal{}, classified(ErrType, "numeric exponent range")
		}
	}
	whole, fraction, ok := numberMantissa(mantissa)
	if !ok {
		return Literal{}, invalid("numeric literal")
	}
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return Literal{Type: Number, Number: "0"}, nil
	}
	power := exponent - len(fraction)
	trimmed := strings.TrimRight(digits, "0")
	power += len(digits) - len(trimmed)
	digits = trimmed
	point := len(digits) + power
	length := len(digits) + 1
	if point <= 0 {
		length = 2 - point + len(digits)
	}
	if point >= len(digits) {
		length = point
	}
	var normalized string
	switch {
	case length > 64:
		normalized = digits[:1]
		if len(digits) > 1 {
			normalized += "." + digits[1:]
		}
		normalized += "e" + strconv.Itoa(point-1)
	case point <= 0:
		normalized = "0." + strings.Repeat("0", -point) + digits
	case point >= len(digits):
		normalized = digits + strings.Repeat("0", point-len(digits))
	default:
		normalized = digits[:point] + "." + digits[point:]
	}
	if sign == "-" {
		normalized = "-" + normalized
	}
	return Literal{Type: Number, Number: json.Number(strings.Clone(normalized))}, nil
}

// ParseNumberSpelling returns an owned scalar number for forwarding. It checks
// decimal syntax and MaxBytes. It leaves the exponent unchanged regardless of
// its magnitude. NumberSpelling holds raw and Number uses JSON number syntax.
func (l NumberLimits) ParseNumberSpelling(raw string) (Literal, error) {
	l = l.defaults()
	if err := l.checkNumberInput(raw); err != nil {
		return Literal{}, err
	}
	sign, mantissa, expText := splitNumber(raw)
	if expText != "" {
		digits := expText[1:]
		if len(digits) != 0 && (digits[0] == '+' || digits[0] == '-') {
			digits = digits[1:]
		}
		if digits == "" || !decimalDigits(digits) {
			return Literal{}, invalid("numeric exponent")
		}
	}
	whole, fraction, ok := numberMantissa(mantissa)
	if !ok {
		return Literal{}, invalid("numeric literal")
	}
	spelling := strings.Clone(raw)
	number := spelling
	if sign == "+" || whole == "" || (len(whole) > 1 && whole[0] == '0') || strings.HasSuffix(mantissa, ".") {
		sign = strings.TrimPrefix(sign, "+")
		whole = strings.TrimLeft(whole, "0")
		if whole == "" {
			whole = "0"
		}
		point := ""
		if fraction != "" {
			point = "."
		}
		number = strings.Clone(sign + whole + point + fraction + expText)
	}
	return Literal{Type: Number, Number: json.Number(number), NumberSpelling: spelling}, nil
}

func (l NumberLimits) checkNumberInput(raw string) error {
	if err := l.Validate(); err != nil {
		return err
	}
	if len(raw) > l.MaxBytes {
		return classified(ErrByteLimit, "numeric literal length")
	}
	if raw == "" {
		return invalid("numeric literal")
	}
	return nil
}

func splitNumber(raw string) (sign, mantissa, exponent string) {
	if raw[0] == '+' || raw[0] == '-' {
		sign, raw = raw[:1], raw[1:]
	}
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		return sign, raw[:i], raw[i:]
	}
	return sign, raw, ""
}

func numberMantissa(raw string) (whole, fraction string, ok bool) {
	whole, fraction, _ = strings.Cut(raw, ".")
	return whole, fraction, (whole != "" || fraction != "") && decimalDigits(whole) && decimalDigits(fraction)
}

func decimalDigits(raw string) bool {
	for i := range len(raw) {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

func (o *Options) scalarNumber(raw string) (Literal, error) {
	value, err := o.NumberLimits.ParseNumberLiteral(raw)
	if err == nil && o.PreserveNumberSpelling {
		value.NumberSpelling = strings.Clone(raw)
	}
	return value, err
}

func instantLiteral(typ Type, raw string) (Literal, error) {
	if !validInstantText(typ, raw) {
		return Literal{}, classified(ErrType, "temporal literal syntax or precision")
	}
	layout := time.DateOnly
	if typ == Timestamp {
		layout = time.RFC3339Nano
	}
	t, err := time.Parse(layout, raw)
	if err != nil {
		return Literal{}, classified(ErrType, "temporal literal")
	}
	return Literal{Type: typ, Text: t.Format(layout)}, nil
}

// time.Parse deliberately accepts some forms outside the CQL2 grammar, including
// comma fractions and single-digit hours, and truncates excess fractional digits.
// Validate the complete wire lexeme before using it for calendar/range checks.
func validInstantText(typ Type, raw string) bool {
	if len(raw) < 10 || raw[4] != '-' || raw[7] != '-' {
		return false
	}
	for _, i := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	if typ == Date {
		return len(raw) == 10
	}
	if typ != Timestamp || len(raw) < 20 || len(raw) > 30 || raw[10] != 'T' || raw[13] != ':' || raw[16] != ':' || raw[len(raw)-1] != 'Z' {
		return false
	}
	for _, i := range []int{11, 12, 14, 15, 17, 18} {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	if len(raw) == 20 {
		return raw[19] == 'Z'
	}
	if len(raw) < 22 || raw[19] != '.' {
		return false
	}
	for i := 20; i < len(raw)-1; i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

func intervalLiteral(start, end *Literal) (Literal, error) {
	if start == nil && end == nil {
		return Literal{}, classified(ErrType, "unbounded interval")
	}
	if start != nil && end != nil {
		if start.Type != end.Type {
			return Literal{}, classified(ErrType, "interval granularity")
		}
		// Both endpoints are normalized UTC or YYYY-MM-DD, so timestamps with
		// optional fractions must be compared as instants, not lexicographically.
		layout := time.DateOnly
		if start.Type == Timestamp {
			layout = time.RFC3339Nano
		}
		a, _ := time.Parse(layout, start.Text)
		b, _ := time.Parse(layout, end.Text)
		if a.After(b) {
			return Literal{}, classified(ErrType, "interval endpoint order")
		}
	}
	return Literal{Type: IntervalType, Interval: &Interval{Start: start, End: end}}, nil
}

func intervalEndpoint(raw string) (*Literal, error) {
	if raw == ".." {
		return nil, nil
	}
	typ := Date
	if strings.Contains(raw, "T") {
		typ = Timestamp
	}
	value, err := instantLiteral(typ, raw)
	return &value, err
}

func (v *validation) coerceStringLiteral(e Expression, from, to Type) Type {
	if e.Literal == nil || from != String || to == String {
		return from
	}
	var value Literal
	var err error
	switch to {
	case Number, Integer:
		value, err = v.options.NumberLimits.ParseNumberLiteral(e.Literal.Text)
		if err == nil && to == Integer && !integralNumber(value.Number) {
			return from
		}
	case Date, Timestamp:
		value, err = instantLiteral(to, e.Literal.Text)
	case Boolean:
		switch strings.ToLower(e.Literal.Text) {
		case "true":
			value = Literal{Type: Boolean, Boolean: true}
		case "false":
			value = Literal{Type: Boolean}
		default:
			return from
		}
	default:
		return from
	}
	if err != nil {
		return from
	}
	*e.Literal = value
	return value.Type
}

func integralNumber(number json.Number) bool {
	mantissa, exponent, _ := strings.Cut(string(number), "e")
	power, _ := strconv.Atoi(exponent)
	_, fraction, _ := strings.Cut(mantissa, ".")
	return power >= len(fraction)
}
