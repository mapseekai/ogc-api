package jsonutil_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/internal/jsonutil"
)

func TestOrdinate(t *testing.T) {
	zeros := strings.Repeat("0", 9999)
	for _, tc := range []struct {
		raw     string
		value   float64
		inRange bool
	}{
		{"0." + zeros + "9e10001", 90, true},
		{"-0." + zeros + "90000000000000001e10001", -90, false},
		{"1e-100000", 0, true}, {"-90.000000000000000001", -90, false}, {"9e1", 90, true},
	} {
		var got jsonutil.Ordinate
		if err := json.Unmarshal([]byte(tc.raw), &got); err != nil || got.Value != tc.value || got.Within(90) != tc.inRange {
			t.Errorf("%.30s: %v %v", tc.raw, got, err)
		}
	}
	for _, raw := range []string{"null", `"1"`, "true", "1e9999", "0." + zeros + "1e100000"} {
		var value jsonutil.Ordinate
		if err := json.Unmarshal([]byte(raw), &value); err == nil {
			t.Errorf("accepted %.30s", raw)
		}
	}
}
func TestCheckBounds(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		lon   int
		valid bool
	}{
		{"[170,-90,-170,90]", 0, true}, {"[-90,170,90,-170]", 1, true},
		{"[0,0,180.00000000000000001,1]", 0, false}, {"[-90.000000000000000001,0,90,1]", 1, false},
		{"[0,0,0,1,1,-1e-9999]", 0, false}, {"[1,2,3,1.999999999999999999]", -1, false},
		{"[null,0,1,1]", 0, false}, {"[1,2,3]", 0, false}, {"[1000,2000,3000,4000]", -1, true},
	} {
		var raw []json.RawMessage
		if err := json.Unmarshal([]byte(tc.raw), &raw); err != nil {
			t.Fatal(err)
		}
		if (jsonutil.CheckBounds(raw, tc.lon) == nil) != tc.valid {
			t.Errorf("%s: expected valid=%v", tc.raw, tc.valid)
		}
	}
}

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
