package coverages_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/coverages"
	"github.com/mapseekai/ogc-api/response"
)

func TestCoverageDefaultBBoxDimensions(t *testing.T) {
	const box = "170,-10,1,-170,10,2"
	s := coverages.Service{CRS: []string{common.CRS84, common.CRS84h}}
	q, err := coverages.ParseQuery(common.Query{"bbox": box}, s)
	if err != nil || len(q.BBox) != 6 || q.BBoxCRS != common.CRS84 {
		t.Fatal(q, err)
	}
	for _, values := range []common.Query{{"bbox": box, "bbox-crs": common.CRS84}, {"bbox": "170,-10,2,-170,10,1"}, {"bbox": "170,-91,1,-170,10,2"}} {
		if _, err := coverages.ParseQuery(values, s); err == nil {
			t.Errorf("accepted %v", values)
		}
	}
}

func TestCoverageNativeBounds(t *testing.T) {
	const epsg = "http://www.opengis.net/def/crs/EPSG/0/"
	for _, tc := range []struct {
		crs, bbox string
		valid     bool
	}{
		{epsg + "4326", "-10,170,10,-170", true}, {epsg + "4326", "91,0,92,1", false},
		{epsg + "4979", "-10,170,0,10,-170,1", true}, {epsg + "4979", "-10,170,2,10,-170,1", false},
		{common.CRS84h, "170,-10,1,-170,10,2", true}, {common.CRS84h, "170,-10,179,10", false},
		{epsg + "3857", "91,0,92,1", true}, {"urn:test:projected", "100,200,110,210", true},
	} {
		t.Run(tc.crs+tc.bbox, func(t *testing.T) {
			_, err := coverages.ParseQuery(common.Query{"bbox": tc.bbox, "bbox-crs": tc.crs}, coverages.Service{CRS: []string{tc.crs}})
			if (err == nil) != tc.valid {
				t.Fatal(err)
			}
		})
	}
}

func TestSubsetLongDecimalOrder(t *testing.T) {
	n := "10000000000000001111" + strings.Repeat("0", 781) + "e-800"
	if _, err := coverages.ParseSubsets("x("+n+":1)", []string{"x"}); err == nil {
		t.Error("accepted descending interval")
	}
	s, err := coverages.ParseSubsets("x(1:"+n+")", []string{"x"})
	if err != nil || len(s) != 1 || s[0].Upper != n {
		t.Error("lost ordered decimal", err)
	}
}

func TestSubsetExactOrder(t *testing.T) {
	for _, tc := range []struct {
		lower, upper string
		valid        bool
	}{
		{"9007199254740993", "9007199254740992", false}, {"9007199254740992", "9007199254740993", true},
		{"1.0000000000000001", "1", false}, {"-1", "-1.0000000000000001", false},
		{"10000000000000001e-16", "1e0", false}, {"010.0", "1e1", true}, {"1e-400", "0", false},
		{"0x1p2", "0x1p1", false}, {"1_000.00", "1000", true}, {"1_000.01", "1000", false},
		{"*", "-5", true}, {`"2026-10-14T00:00:00Z"`, `"2026-10-15T00:00:00Z"`, true},
	} {
		raw := "x(" + tc.lower + ":" + tc.upper + ")"
		t.Run(raw, func(t *testing.T) {
			subsets, err := coverages.ParseSubsets(raw, []string{"x"})
			if (err == nil) != tc.valid || tc.valid && (len(subsets) != 1 || subsets[0].Lower != tc.lower || subsets[0].Upper != tc.upper) {
				t.Fatal(subsets, err)
			}
		})
	}
}

func TestCoverageSubsetGrammar(t *testing.T) {
	axes := []string{"x", "y", "time"}
	tests := []struct {
		value string
		valid bool
		count int
	}{
		{`x(1:2),y(3)`, true, 2},
		{`time("2026-10-14T00:00:00Z":"2026-10-15T00:00:00Z")`, true, 1},
		{`x(*:5)`, true, 1},
		{`x(3:1)`, false, 0},
		{`x(NaN)`, false, 0},
		{`x(1),x(2)`, false, 0},
		{`unknown(1)`, false, 0},
		{`x(1),`, false, 0},
		{`x(1:2:3)`, false, 0},
		{`x("unclosed)`, false, 0},
		{``, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			subsets, err := coverages.ParseSubsets(tt.value, axes)
			if (err == nil) != tt.valid || tt.valid && len(subsets) != tt.count {
				t.Fatal(subsets, err)
			}
		})
	}
}

func TestCoverageReaderPolicy(t *testing.T) {
	s, err := (coverages.Service{Reader: coverages.ReaderFunc(func(context.Context, coverages.Request) (response.Payload, error) { return response.Payload{}, nil }), Formats: []string{"image/tiff"}, Axes: []string{"x"}, Properties: []string{"temperature"}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	request, err := coverages.ParseQuery(common.Query{"subset": "x(0:10)", "properties": "temperature"}, s)
	if err != nil || len(request.Subsets) != 1 || len(request.Properties) != 1 {
		t.Fatal(request, err)
	}
	for _, bad := range []common.Query{{"properties": "unknown"}, {"properties": "temperature,temperature"}, {"crs": "EPSG:3857"}, {"scale-factor": "2"}} {
		t.Run(fmt.Sprint(bad), func(t *testing.T) {
			if _, err := coverages.ParseQuery(bad, s); err == nil {
				t.Fatal("accepted", bad)
			}

		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`x(1:2),time("2026-10-14T00:00:00Z")`)
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) <= 4096 {
			_, _ = coverages.ParseSubsets(input, []string{"x", "y", "time"})
		}
	})
}
