package jsonutil_test

import (
	"testing"

	"github.com/mapseekai/ogc-api/internal/jsonutil"
)

func TestCompareDecimal(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"-0.00e4", "0", 0}, {"001.20", "12e-1", 0}, {"+.09", "0.1", -1},
		{"-1.2000000000000001", "-1.20", -1}, {"2e-99999999999999999999", "1e-99999999999999999999", 1},
		{"1e-99999999999999999999", "10e-100000000000000000000", 0},
		{"1001", "1000", 1}, {"0.00001", "0", 1}, {"-1e-400", "0", -1},
	} {
		if jsonutil.CompareDecimal(tc.a, tc.b) != tc.want || jsonutil.CompareDecimal(tc.b, tc.a) != -tc.want {
			t.Errorf("comparing %s and %s, want %d", tc.a, tc.b, tc.want)
		}
	}
}
