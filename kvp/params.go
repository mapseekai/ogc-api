// Package kvp reads query parameters without losing empty or repeated fields.
package kvp

import (
	"iter"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mapseekai/ogc-api/owscore"
)

// Params owns a parsed query and preserves missing, empty and repeated fields.
// Its zero value is an empty query. Read methods are safe for concurrent use;
// returned maps and slices are independent copies.
type Params struct {
	raw            string
	values         map[string][]parameter
	queryBytes     int
	parameterCount int
}

// DecodedParameter is one occurrence of an already decoded name and value.
// With a non-nil Items slice, list readers use those items verbatim, including
// literal commas. Set Value only for scalars and unsplit lists.
type DecodedParameter struct {
	Name  string
	Value string
	Items []string
}

// Parse validates and copies a raw query before decoding each field once.
// It applies default limits to zero fields and rejects malformed text and escapes.
// On error, discard the possibly partial Params value.
func Parse(raw string, limits owscore.Limits) (Params, error) {
	return ParseWithMultilineValues(raw, limits)
}

// ParseWithMultilineValue permits CR and LF only in the named parameter's
// value, for protocols that embed XML such as WFS FILTER. Names are matched
// case-insensitively. The caller must validate the embedded content.
func ParseWithMultilineValue(raw string, limits owscore.Limits, name string) (Params, error) {
	return ParseWithMultilineValues(raw, limits, name)
}

// ParseWithMultilineValues permits CR and LF in the scalar values of the
// named parameters. Names use ASCII case folding. As with ParseWithMultilineValue,
// callers must validate the embedded content. With no names this is Parse.
func ParseWithMultilineValues(raw string, limits owscore.Limits, names ...string) (Params, error) {
	if err := limits.Validate(); err != nil {
		return Params{}, err
	}
	limits = limits.Defaults()
	if len(raw) > limits.MaxQueryBytes {
		return Params{}, queryTooLarge()
	}
	count := 0
	if raw != "" {
		count = strings.Count(raw, "&") + 1
	}
	if count > limits.MaxParameters {
		return Params{}, tooManyParameters()
	}
	raw = strings.Clone(raw)
	p := Params{raw: raw, values: make(map[string][]parameter, count), queryBytes: len(raw), parameterCount: count}
	for item := range strings.SplitSeq(raw, "&") {
		if item == "" {
			continue
		}
		name, value, _ := strings.Cut(item, "=")
		n, err := url.QueryUnescape(name)
		if err != nil || n == "" || !validText(n) {
			return p, owscore.Invalid("QUERY")
		}
		key := Key(n)
		v, err := url.QueryUnescape(value)
		if err != nil || !validScalar(key, v, names) {
			return p, owscore.Invalid(key)
		}
		p.values[key] = append(p.values[key], parameter{text: v, raw: value, escaped: true, folded: n != key})
	}
	return p, nil
}

// FromValues copies already decoded values. A present name with no values counts
// as one empty occurrence. List readers split these values on decoded commas.
// Use FromDecoded when list separators and literal commas are already distinguished.
func FromValues(values url.Values, limits owscore.Limits) (Params, error) {
	if err := limits.Validate(); err != nil {
		return Params{}, err
	}
	limits = limits.Defaults()
	if len(values) > limits.MaxParameters {
		return Params{}, tooManyParameters()
	}
	return fromDecoded(func(yield func(DecodedParameter) bool) {
		for _, name := range slices.Sorted(maps.Keys(values)) {
			if len(values[name]) == 0 && !yield(DecodedParameter{Name: name}) {
				return
			}
			for _, value := range values[name] {
				if !yield(DecodedParameter{Name: name, Value: value}) {
					return
				}
			}
		}
	}, limits, nil)
}

// FromDecoded copies decoded occurrences in order. It validates text and applies
// query limits to decoded names and content, counting the field and list separators.
// Hosts that decode the wire query must also bound it before decoding.
func FromDecoded(values []DecodedParameter, limits owscore.Limits) (Params, error) {
	return FromDecodedWithMultilineValues(values, limits)
}

// FromDecodedWithMultilineValue accepts CR and LF in the named scalar value,
// matching ParseWithMultilineValue. List items retain the usual text checks.
func FromDecodedWithMultilineValue(values []DecodedParameter, limits owscore.Limits, name string) (Params, error) {
	return FromDecodedWithMultilineValues(values, limits, name)
}

// FromDecodedWithMultilineValues applies ParseWithMultilineValues to decoded
// parameters. List items retain the usual text checks for all names.
func FromDecodedWithMultilineValues(values []DecodedParameter, limits owscore.Limits, names ...string) (Params, error) {
	if err := limits.Validate(); err != nil {
		return Params{}, err
	}
	limits = limits.Defaults()
	if len(values) > limits.MaxParameters {
		return Params{}, tooManyParameters()
	}
	return fromDecoded(slices.Values(values), limits, names)
}

// RawQuery returns the original escaped query, not a serialization of merged route values.
// The raw query may contain credentials. Decoded constructors return an empty string.
func (p Params) RawQuery() string { return p.raw }

// CheckLimits rechecks the input budget applied before trusted route values or
// defaults were added. It uses wire bytes when the input was a raw query.
func (p Params) CheckLimits(limits owscore.Limits) error {
	if err := limits.Validate(); err != nil {
		return err
	}
	limits = limits.Defaults()
	if p.queryBytes > limits.MaxQueryBytes {
		return queryTooLarge()
	}
	if p.parameterCount > limits.MaxParameters {
		return tooManyParameters()
	}
	return nil
}

// Has reports whether a case-insensitive parameter name occurs, even with an empty value.
func (p Params) Has(name string) bool { return len(p.values[Key(name)]) != 0 }

// One returns a decoded singleton value and whether it was present.
// Repeated names, including names differing only in ASCII case, return an error.
func (p Params) One(name string) (string, bool, error) {
	vs := p.values[Key(name)]
	if len(vs) == 0 {
		return "", false, nil
	}
	if len(vs) > 1 {
		return "", true, owscore.Fail(owscore.InvalidParameter, name, "Repeated singleton parameter")
	}
	return vs[0].text, true, nil
}

// Unique rejects repeated occurrences of the named parameters; absent names are allowed.
func (p Params) Unique(names ...string) error {
	for _, name := range names {
		if _, _, err := p.One(name); err != nil {
			return err
		}
	}
	return nil
}

// CheckUppercase rejects names containing lowercase ASCII letters. Call it
// before WithLastValues to check every occurrence. When multiple fields fail,
// the error identifies the first folded key in lexical order.
func (p Params) CheckUppercase() error {
	var bad string
	for key, vs := range p.values {
		for _, v := range vs {
			if v.folded && (bad == "" || key < bad) {
				bad = key
			}
		}
	}
	if bad != "" {
		return owscore.Invalid(bad)
	}
	return nil
}

// WithLastValues selects the last occurrence of each name without changing
// the original input, escaped list boundaries or the charged request budget.
func (p Params) WithLastValues() Params {
	p.values = maps.Clone(p.values)
	for name, vs := range p.values {
		p.values[name] = vs[len(vs)-1:]
	}
	return p
}

// All returns an independently mutable map of ASCII-folded names to decoded values.
// Value order within each parameter is preserved.
func (p Params) All() map[string][]string {
	out := make(map[string][]string, len(p.values))
	for k, vs := range p.values {
		for _, v := range vs {
			out[k] = append(out[k], v.text)
		}
	}
	return out
}

// Except returns a copy of all decoded fields except the case-insensitive names supplied.
func (p Params) Except(names ...string) map[string][]string {
	out := p.All()
	for _, name := range names {
		delete(out, Key(name))
	}
	return out
}

// List splits raw queries before decoding, so %2C stays inside an identifier.
// It splits FromValues input on decoded commas and honors explicit list items.
func (p Params) List(name string) ([]string, bool, error) {
	return p.ListLimit(name, 0)
}

// ListLimit counts literal commas before allocating or decoding the list.
// A zero maximum is unlimited; a negative maximum is an invalid configuration.
func (p Params) ListLimit(name string, maximum int) ([]string, bool, error) {
	return p.list(name, maximum, false)
}

// DecodedList splits even percent-encoded commas in a raw query. Explicit list
// items supplied through FromDecoded retain their literal commas.
func (p Params) DecodedList(name string) ([]string, bool, error) {
	return p.list(name, 0, true)
}

// Merge binds trusted route values, rejecting conflicting query values.
// Equal values are tolerated, but repeated query parameters are not.
func (p Params) Merge(values map[string]string) (Params, error) {
	out := p
	out.values = make(map[string][]parameter, len(p.values)+len(values))
	maps.Copy(out.values, p.values)
	for name, value := range values {
		name = Key(name)
		existing, present, err := out.One(name)
		if err != nil {
			return Params{}, err
		}
		if present && existing != value {
			return Params{}, owscore.Fail(owscore.InvalidParameter, name, "Conflicting route and query values")
		}
		if !validText(value) {
			return Params{}, owscore.Invalid(name)
		}
		out.values[name] = []parameter{{text: value, items: []string{value}}}
	}
	return out, nil
}

// WithDefaults returns an effective view with trusted singleton defaults for
// missing keys. Named empty singleton values are treated as missing in that
// view. Repeated input values are retained, along with the original input budget.
func (p Params) WithDefaults(defaults map[string]string, emptyAsMissing []string) (Params, error) {
	if len(defaults) == 0 && len(emptyAsMissing) == 0 {
		return p, nil
	}
	out := p
	out.values = make(map[string][]parameter, len(p.values)+len(defaults))
	maps.Copy(out.values, p.values)
	for _, name := range emptyAsMissing {
		key := Key(name)
		if values := out.values[key]; len(values) == 1 && values[0].text == "" {
			delete(out.values, key)
		}
	}
	seen := make(map[string]bool, len(defaults))
	for _, name := range slices.Sorted(maps.Keys(defaults)) {
		key := Key(name)
		value := defaults[name]
		if name == "" || !validText(name) || !validText(value) || seen[key] {
			return Params{}, owscore.Invalid(key)
		}
		seen[key] = true
		if !out.Has(key) {
			out.values[key] = []parameter{{text: value}}
		}
	}
	return out, nil
}

func (p Params) list(name string, maximum int, splitDecoded bool) ([]string, bool, error) {
	if maximum < 0 {
		return nil, false, owscore.Invalid("LIMIT")
	}
	_, exists, err := p.One(name)
	if err != nil || !exists {
		return nil, exists, err
	}
	value := p.values[Key(name)][0]
	if value.items != nil {
		if maximum > 0 && len(value.items) > maximum {
			return nil, true, tooManyListItems(name)
		}
		return slices.Clone(value.items), true, nil
	}
	text := value.text
	escaped := value.escaped && !splitDecoded
	if escaped {
		text = value.raw
	}
	if maximum > 0 && strings.Count(text, ",") >= maximum {
		return nil, true, tooManyListItems(name)
	}
	parts := strings.Split(text, ",")
	if escaped {
		for i, part := range parts {
			parts[i], err = url.QueryUnescape(part)
			if err != nil {
				return nil, true, owscore.Invalid(name)
			}
		}
	}
	return parts, true, nil
}

// Reader keeps the first error while collecting typed fields.
type Reader struct {
	Params Params
	Err    error
}

// String reads a singleton field and records missing, empty or duplicate-value errors.
// Required controls presence; allowEmpty controls an explicitly empty value.
func (r *Reader) String(name string, required, allowEmpty bool) string {
	value, exists, err := r.Params.One(name)
	r.SetError(err)
	if required && !exists {
		r.SetError(owscore.Missing(name))
	}
	if exists && !allowEmpty && value == "" {
		r.SetError(owscore.Invalid(name))
	}
	return value
}

// List reads an unbounded list and records missing or duplicate-value errors.
// Use ListLimit when an operation imposes a smaller item budget.
func (r *Reader) List(name string, required bool) []string {
	return r.ListLimit(name, required, 0)
}

// ListLimit reads a list with a pre-allocation item limit and retains the first error.
func (r *Reader) ListLimit(name string, required bool, maximum int) []string {
	value, exists, err := r.Params.ListLimit(name, maximum)
	r.SetError(err)
	if required && !exists {
		r.SetError(owscore.Missing(name))
	}
	return value
}

// Uint reads an unsigned decimal singleton and retains any parsing error.
// Fallback is used only for an absent field; a missing required field still sets Err.
func (r *Reader) Uint(name string, required bool, fallback uint64) uint64 {
	value := r.String(name, required, false)
	if !r.Params.Has(name) {
		return fallback
	}
	n, err := ParseUint(value)
	if err != nil {
		r.SetError(owscore.Invalid(name))
	}
	return n
}

// SetError retains the first non-nil error; later errors do not replace its locator.
func (r *Reader) SetError(err error) {
	if r.Err == nil {
		r.Err = err
	}
}

// Value preserves the original spelling and escaped bytes alongside decoded text.
// Resource values are never case-folded.
type Value struct{ Name, RawName, RawValue, Text string }

// Key folds ASCII parameter names only. Resource identifiers remain unchanged.
func Key(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// ParseUint accepts only non-empty ASCII decimal digits that fit in uint64.
// Signs, fractions, whitespace and overflow return an error.
func ParseUint(value string) (uint64, error) {
	if value == "" {
		return 0, owscore.Invalid("NUMBER")
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return 0, owscore.Invalid("NUMBER")
		}
	}
	return strconv.ParseUint(value, 10, 64)
}

type parameter struct {
	text, raw       string
	items           []string
	escaped, folded bool
}

func fromDecoded(values iter.Seq[DecodedParameter], limits owscore.Limits, multiline []string) (Params, error) {
	p := Params{values: make(map[string][]parameter)}
	for field := range values {
		if p.parameterCount >= limits.MaxParameters {
			return Params{}, tooManyParameters()
		}
		if p.parameterCount > 0 {
			p.queryBytes++
		}
		p.parameterCount++
		if len(field.Name) >= limits.MaxQueryBytes-p.queryBytes {
			return Params{}, queryTooLarge()
		}
		p.queryBytes += len(field.Name) + 1
		if field.Name == "" || !validText(field.Name) {
			return Params{}, owscore.Invalid("QUERY")
		}
		key := Key(field.Name)
		value, bytes, err := decodedParameter(key, field, limits.MaxQueryBytes-p.queryBytes, multiline)
		if err != nil {
			return Params{}, err
		}
		p.queryBytes += bytes
		value.folded = key != field.Name
		p.values[key] = append(p.values[key], value)
	}
	return p, nil
}

func decodedParameter(key string, field DecodedParameter, maximum int, multiline []string) (parameter, int, error) {
	if field.Items == nil {
		if len(field.Value) > maximum {
			return parameter{}, 0, queryTooLarge()
		}
		if !validScalar(key, field.Value, multiline) {
			return parameter{}, 0, owscore.Invalid(key)
		}
		return parameter{text: strings.Clone(field.Value)}, len(field.Value), nil
	}
	if field.Value != "" {
		return parameter{}, 0, owscore.Invalid(key)
	}
	bytes := max(len(field.Items)-1, 0)
	if bytes > maximum {
		return parameter{}, 0, queryTooLarge()
	}
	for _, value := range field.Items {
		if len(value) > maximum-bytes {
			return parameter{}, 0, queryTooLarge()
		}
		if !validText(value) {
			return parameter{}, 0, owscore.Invalid(key)
		}
		bytes += len(value)
	}
	items := slices.Clone(field.Items)
	for i, value := range items {
		items[i] = strings.Clone(value)
	}
	return parameter{text: strings.Join(items, ","), items: items}, bytes, nil
}

func queryTooLarge() error {
	return owscore.Fail(owscore.TooLarge, "QUERY", "Query exceeds the configured limit")
}

func tooManyParameters() error {
	return owscore.Fail(owscore.TooLarge, "QUERY", "Too many query parameters")
}

func tooManyListItems(name string) error {
	return owscore.Fail(owscore.TooLarge, name, "Too many list items")
}

func validScalar(key, value string, multiline []string) bool {
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return false
	}
	if !strings.ContainsAny(value, "\r\n") {
		return true
	}
	for _, name := range multiline {
		if Key(name) == key {
			return true
		}
	}
	return false
}

func validText(s string) bool { return utf8.ValidString(s) && !strings.ContainsAny(s, "\x00\r\n") }
