package jsonutil

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Ordinate stores the finite value used by numeric encoders and whether
// rounding hid a value just beyond a geographic boundary.
type Ordinate struct {
	Value  float64
	beyond bool
}

// UnmarshalJSON accepts only a JSON number. Callers supply a validated JSON token.
func (o *Ordinate) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 || raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return fmt.Errorf("expected numeric ordinate")
	}
	token := string(raw)
	// Normalize long decimal shifts before ParseFloat can saturate its
	// exponent counter. Do not expand the power of ten.
	if len(token) > 512 {
		sign, digits, order := decimalParts(token)
		switch {
		case sign == 0:
			token = "0"
		case order.Cmp(big.NewInt(309)) > 0:
			return fmt.Errorf("ordinate overflow")
		case order.Cmp(big.NewInt(-323)) < 0:
			token = "0"
		default:
			token = digits[:1] + "." + digits[1:] + "e" + strconv.FormatInt(order.Int64()-1, 10)
			if sign < 0 {
				token = "-" + token
			}
		}
	}
	v, err := strconv.ParseFloat(token, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return fmt.Errorf("invalid ordinate")
	}
	magnitude := math.Abs(v)
	o.Value = v
	o.beyond = (magnitude == 90 || magnitude == 180) && CompareDecimal(strings.TrimPrefix(token, "-"), strconv.Itoa(int(magnitude))) > 0
	return nil
}

// Within checks both signs of a longitude (180) or latitude (90) limit.
func (o Ordinate) Within(limit float64) bool {
	magnitude := math.Abs(o.Value)
	return magnitude < limit || magnitude == limit && !o.beyond
}

// ErrBounds indicates a dimension, range or ordering failure in a numeric bbox.
var ErrBounds = errors.New("invalid bounding box")

// CheckBounds checks a bbox made of original JSON tokens. Only longitude
// may wrap. Use -1 for projected coordinates. A nonnumeric token or overflow
// returns a parsing error distinct from ErrBounds.
func CheckBounds(raw []json.RawMessage, longitude int) error {
	// Preserve the numeric error even when the dimension is also invalid.
	var values [6]Ordinate
	for i, token := range raw {
		var value Ordinate
		if err := value.UnmarshalJSON(token); err != nil {
			return err
		}
		if i < len(values) {
			values[i] = value
		}
	}
	if len(raw) != 4 && len(raw) != 6 {
		return ErrBounds
	}
	dim := len(raw) / 2
	for i := range dim {
		lo, hi := values[i], values[i+dim]
		if i == longitude {
			if !lo.Within(180) || !hi.Within(180) {
				return ErrBounds
			}
			continue
		}
		if longitude >= 0 && i < 2 && (!lo.Within(90) || !hi.Within(90)) {
			return ErrBounds
		}
		if lo.Value > hi.Value || lo.Value == hi.Value && CompareDecimal(string(raw[i]), string(raw[i+dim])) > 0 {
			return ErrBounds
		}
	}
	return nil
}

// EqualPosition compares the decimal values of two GeoJSON endpoints.
// Callers still validate every position's type, dimensions and range.
func EqualPosition(first, last json.RawMessage) bool {
	if bytes.Equal(first, last) {
		return true
	}
	var a, b []json.Number
	if json.Unmarshal(first, &a) != nil || json.Unmarshal(last, &b) != nil || len(a) != len(b) {
		return false
	}
	for i, n := range a {
		if CompareDecimal(string(n), string(b[i])) != 0 {
			return false
		}
	}
	return true
}

// CompareDecimal orders validated decimal tokens without rounding or expanding powers of ten.
func CompareDecimal(a, b string) int {
	if a == b {
		return 0
	}
	sa, da, ea := decimalParts(a)
	sb, db, eb := decimalParts(b)
	if sa != sb {
		return cmp.Compare(sa, sb)
	}
	if c := ea.Cmp(&eb); c != 0 {
		return sa * c
	}
	return sa * strings.Compare(da, db)
}

// The order of magnitude is the decimal point's position relative to the first
// significant digit. Only the exponent needs integer arithmetic, even for 1e-999999.
func decimalParts(s string) (sign int, digits string, order big.Int) {
	sign = 1
	if strings.HasPrefix(s, "-") {
		sign = -1
	}
	s = strings.TrimLeft(s, "+-")
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		order.SetString(s[i+1:], 10)
		s = s[:i]
	}
	whole, fraction, _ := strings.Cut(s, ".")
	digits = strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, "", big.Int{}
	}
	order.Add(&order, big.NewInt(int64(len(digits)-len(fraction))))
	return sign, strings.TrimRight(digits, "0"), order
}
