package common

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Query holds case-sensitive OGC API parameters. Each parameter occurs once.
// It is exclusively owned by one request and may be passed to an external backend.
type Query map[string]string

// Interval records a datetime instant or an inclusive interval. Nil endpoints are open.
type Interval struct {
	Start   *time.Time
	End     *time.Time
	Instant bool
}

// ParseQuery bounds allocation before decoding and rejects duplicates and invalid escapes.
// Non-positive limits are programming errors, not requests for unbounded parsing.
func ParseQuery(raw string, maxBytes, maxParameters int) (Query, error) {
	if maxBytes <= 0 || maxParameters <= 0 {
		return nil, Invalid("query limits")
	}
	if len(raw) > maxBytes {
		return nil, &Error{Status: 414, Code: "RequestTooLarge", Description: "Query exceeds the configured limit"}
	}
	if raw == "" {
		return Query{}, nil
	}
	if strings.Count(raw, "&")+1 > maxParameters {
		return nil, Invalid("query parameter count")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, Invalid("query")
	}
	return singleQuery(values)
}

// QueryFromValues validates already-decoded, case-sensitive parameters and
// returns a new Query. Each key must have exactly one value, which may be empty.
// Limits must be positive. Count repeated keys once per value, and charge the
// decoded byte lengths of the key and value for every occurrence. The transport
// is responsible for bounding raw bytes before decoding.
func QueryFromValues(values url.Values, maxBytes, maxParameters int) (Query, error) {
	if maxBytes <= 0 || maxParameters <= 0 {
		return nil, Invalid("query limits")
	}
	if len(values) > maxParameters {
		return nil, Invalid("query parameter count")
	}
	remaining := maxParameters
	for _, entries := range values {
		if len(entries) > remaining {
			return nil, Invalid("query parameter count")
		}
		remaining -= len(entries)
	}
	for key, entries := range values {
		for _, value := range entries {
			if len(key) > maxBytes || len(value) > maxBytes-len(key) {
				return nil, &Error{Status: 414, Code: "RequestTooLarge", Description: "Query exceeds the configured limit"}
			}
			maxBytes -= len(key) + len(value)
		}
	}
	return singleQuery(values)
}

func singleQuery(values url.Values) (Query, error) {
	query := make(Query, len(values))
	for key, values := range values {
		if key == "" || len(values) != 1 || !utf8.ValidString(key) || !utf8.ValidString(values[0]) {
			return nil, Invalid("query")
		}
		query[key] = values[0]
	}
	return query, nil
}

// Only rejects unrecognized parameters instead of silently ignoring filters.
func (q Query) Only(names ...string) error {
	for name := range q {
		if !slices.Contains(names, name) {
			return Invalid("query")
		}
	}
	return nil
}

// Integer reads an unsigned decimal parameter in the inclusive permitted range.
func (q Query) Integer(name string, fallback, min, max uint64) (uint64, error) {
	value, present := q[name]
	if !present {
		return fallback, nil
	}
	if value == "" {
		return 0, Invalid(name)
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return 0, Invalid(name)
		}
	}
	number, err := strconv.ParseUint(value, 10, 64)
	if err != nil || number < min || number > max {
		return 0, Invalid(name)
	}
	return number, nil
}

// PageLimit parses a positive decimal limit and caps it at maximum.
// A missing limit uses fallback. Callers must supply 0 < fallback <= maximum.
// Clamping also applies when the decimal value exceeds uint64.
func (q Query) PageLimit(fallback, maximum uint64) (uint64, error) {
	raw, present := q["limit"]
	if !present {
		return fallback, nil
	}
	if raw == "" {
		return 0, Invalid("limit")
	}
	var value uint64
	for _, character := range raw {
		if character < '0' || character > '9' {
			return 0, Invalid("limit")
		}
		digit := uint64(character - '0')
		if value > maximum/10 || value == maximum/10 && digit > maximum%10 {
			value = maximum
		} else {
			value = value*10 + digit
		}
	}
	if value == 0 {
		return 0, Invalid("limit")
	}
	return value, nil
}

// ParseBBox reads a four- or six-coordinate bounding box. CRS84 longitude may
// cross the antimeridian; other axes must remain ordered. Values must be finite.
func ParseBBox(value string, geographic bool) ([]float64, error) {
	bbox, err := parseBBoxValues(value)
	if err != nil {
		return nil, err
	}
	if err := ValidateBBox(bbox, geographic); err != nil {
		return nil, err
	}
	return bbox, nil
}

func parseBBoxValues(value string) ([]float64, error) {
	size := strings.Count(value, ",") + 1
	if size != 4 && size != 6 {
		return nil, Invalid("bbox")
	}
	parts := strings.Split(value, ",")
	bbox := make([]float64, size)
	for i, part := range parts {
		number, err := strconv.ParseFloat(part, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, Invalid("bbox")
		}
		bbox[i] = number
	}
	return bbox, nil
}

// ValidateBBox checks dimensions, finite values, axis order and optional CRS84 ranges.
func ValidateBBox(bbox []float64, geographic bool) error {
	if len(bbox) != 4 && len(bbox) != 6 {
		return Invalid("bbox")
	}
	half := len(bbox) / 2
	for i, n := range bbox {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return Invalid("bbox")
		}
		if i < half && !(geographic && i == 0) && n > bbox[i+half] {
			return Invalid("bbox")
		}
	}
	if geographic && (bbox[0] < -180 || bbox[0] > 180 || bbox[half] < -180 || bbox[half] > 180 ||
		bbox[1] < -90 || bbox[1] > 90 || bbox[half+1] < -90 || bbox[half+1] > 90) {
		return Invalid("bbox")
	}
	return nil
}

// DatetimeOptions parses strict RFC 3339 syntax with either case of T and Z.
type DatetimeOptions struct {
	// AllowLeapSecond accepts :60 at the end of June or December in UTC.
	// This checks the time window, not a historical table of leap seconds.
	AllowLeapSecond bool
}

var strictTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9}0*)?([Zz]|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

// Parse accepts instants and inclusive intervals with at most one open end.
// Fractional digits beyond nanoseconds must be zero. Leap seconds map to
// the following second without changing the fractional part.
func (o DatetimeOptions) Parse(value string) (Interval, error) {
	var interval Interval
	start, end, bounded := strings.Cut(value, "/")
	if !bounded {
		t, err := o.timestamp(value)
		if err != nil {
			return interval, Invalid("datetime")
		}
		return Interval{Start: &t, End: &t, Instant: true}, nil
	}
	parse := func(value string) (*time.Time, error) {
		if value == ".." || value == "" {
			return nil, nil
		}
		t, err := o.timestamp(value)
		return &t, err
	}
	var err error
	if interval.Start, err = parse(start); err != nil {
		return Interval{}, Invalid("datetime")
	}
	if interval.End, err = parse(end); err != nil {
		return Interval{}, Invalid("datetime")
	}
	if interval.Start == nil && interval.End == nil {
		return Interval{}, Invalid("datetime")
	}
	if interval.Start != nil && interval.End != nil && interval.Start.After(*interval.End) {
		return Interval{}, Invalid("datetime")
	}
	return interval, nil
}

func (o DatetimeOptions) timestamp(raw string) (time.Time, error) {
	if !strictTimestamp.MatchString(raw) {
		return time.Time{}, Invalid("datetime")
	}
	raw = strings.ToUpper(raw)
	if raw[17:19] != "60" || !o.AllowLeapSecond {
		return time.Parse(time.RFC3339Nano, raw)
	}
	t, err := time.Parse(time.RFC3339Nano, raw[:17]+"59"+raw[19:])
	if err != nil {
		return time.Time{}, err
	}
	utc := t.UTC()
	if utc.Hour() != 23 || utc.Minute() != 59 || !(utc.Month() == time.June && utc.Day() == 30 || utc.Month() == time.December && utc.Day() == 31) {
		return time.Time{}, Invalid("datetime")
	}
	return utc.Add(time.Second), nil
}

// ParseDatetime accepts RFC 3339 instants and inclusive intervals with uppercase
// T and Z. It rejects fractions that cannot be represented in nanoseconds.
// Use DatetimeOptions.Parse to allow lowercase separators or opt into leap seconds.
func ParseDatetime(value string) (Interval, error) {
	if strings.ContainsAny(value, "tz") {
		return Interval{}, Invalid("datetime")
	}
	return DatetimeOptions{}.Parse(value)
}
