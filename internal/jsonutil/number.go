package jsonutil

import (
	"bytes"
	"cmp"
	"encoding/json"
	"math/big"
	"strings"
)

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
