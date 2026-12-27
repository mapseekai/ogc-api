package features_test

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func TestGeometryBoundsCause(t *testing.T) {
	crs := featureCRS(t, common.CRS84)
	for _, tc := range []struct {
		raw    string
		bounds bool
	}{
		{"[0,100,1,101]", true}, {"[0,0,1,-1]", true}, {"[0,1,2]", true}, {"[0,0,180.0000000000000001,1]", true},
		{"[null]", false}, {`["x"]`, false}, {"[1e400]", false}, {"null", false}, {"[0,null,1,2]", false}, {`[0,"1",2,3]`, false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			f := features.Feature{CRS: crs, Geometry: json.RawMessage(`{"type":"Point","coordinates":[1,2],"bbox":` + tc.raw + "}")}
			check := func(err error) {
				t.Helper()
				var cause *common.Error
				if err == nil || errors.As(err, &cause) != tc.bounds || cause != nil && cause.Status != 400 {
					t.Errorf("unexpected bbox error %v", err)
				}
			}
			_, err := features.EncodeFeature(f, 4096)
			check(err)
			it := &crsStreamCursor{feature: f}
			p, err := features.Stream(t.Context(), features.Page{CRS: crs, Items: it}, nil, 1, 4096)
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.ReadAll(p.Body)
			check(err)
			if err = p.Close(); err != nil || it.closed != 1 {
				t.Fatal(err, it.closed)
			}
		})
	}
}

func TestLongOrdinate(t *testing.T) {
	for _, tc := range []struct {
		exponent string
		valid    bool
	}{{"10000", true}, {"100000", false}} {
		geometry := `{"type":"Point","coordinates":[1,2,0.` + strings.Repeat("0", 9999) + "1e" + tc.exponent + "]}"
		feature := features.Feature{CRS: featureCRS(t, common.CRS84h), Geometry: json.RawMessage(geometry)}
		if _, err := features.EncodeFeature(feature, 65536); (err == nil) != tc.valid {
			t.Errorf("exponent %s: %v", tc.exponent, err)
		}
	}
}

func TestDeclaredGeometryCRSMember(t *testing.T) {
	crs := featureCRS(t, common.CRS84)
	for _, field := range []string{"null", `"` + common.CRS84 + `"`, `{"type":"name","properties":{"name":"EPSG:3857"}}`} {
		t.Run(field, func(t *testing.T) {
			point := `{"type":"Point","coordinates":[1,2],"crs":` + field + "}"
			for _, raw := range []string{point, `{"type":"GeometryCollection","geometries":[` + point + "]}"} {
				f := features.Feature{Geometry: json.RawMessage(raw), CRS: crs}
				if _, err := features.EncodeFeature(f, 4096); err == nil {
					t.Fatal(raw)
				}
				f.CRS = common.CRS{}
				if _, err := features.EncodeFeature(f, 4096); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	f := features.Feature{Geometry: json.RawMessage(`{"type":"Point","coordinates":[1,2]}`), Properties: json.RawMessage(`{"crs":"property"}`), CRS: crs}
	if data, err := features.EncodeFeature(f, 4096); err != nil || !strings.Contains(string(data), `"crs":"property"`) {
		t.Fatal(string(data), err)
	}
}

func TestOutputGeometryUsesDeclaredCRS(t *testing.T) {
	for _, tc := range []struct {
		uri, raw string
		bbox     []float64
		valid    bool
	}{
		{testEPSG3857, `{"type":"Point","coordinates":[13358338.895192828,5621521.486192066]}`, []float64{1e7, 5e6, 2e7, 6e6}, true},
		{testEPSG4326, `{"type":"Point","coordinates":[45,120]}`, []float64{40, 110, 50, 130}, true},
		{testEPSG4326, `{"type":"Point","coordinates":[120,45]}`, nil, false},
		{testEPSG4979, `{"type":"Point","coordinates":[45,120,123]}`, []float64{40, 110, -10, 50, 130, 200}, true},
		{testEPSG4979, `{"type":"Point","coordinates":[45,120]}`, nil, false},
		{common.CRS84h, `{"type":"Point","coordinates":[120,45,123]}`, nil, true},
		{common.CRS84, `{"type":"Point","coordinates":[120,45,123]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[120,45]}`, []float64{40, 1, 30, 2}, true},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":[0,0,3,4]}`, nil, true},
		{common.CRS84, `{"type":"Point","coordinates":[180.0000000000000001,0]}`, nil, false},
		{testEPSG4326, `{"type":"Point","coordinates":[-90.0000000000000001,20]}`, nil, false},
		{testEPSG3857, `{"type":"Point","coordinates":[-90.0000000000000001,200]}`, nil, true},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":[0,1.0000000000000001,2,1]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[180.0,90],"bbox":[170,1.00,-170,1]}`, nil, true},
		{common.CRS84, `{"type":"Point","typ\u0065":"Point","coordinates":[1,2]}`, nil, false},
		{common.CRS84, `{"type":null,"type":"Point","coordinates":[1,2]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[],"coordinates":[1,2]}`, nil, false},
		{common.CRS84, `{"TYPE":"Point","coordinates":[1,2]}`, nil, false},
		{common.CRS84, `{"type":"Point","other":{"bbox":null},"coordinates":[1,2]}`, nil, true},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":null}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":[null,0,3,4]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":null,"BBOX":[0,0,3,4]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":[0,0,3,4],"BBOX":null}`, nil, true},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2],"bbox":null}],"GEOMETRIES":[]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"bbox":null,"bbox":[0,0,3,4]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[1,2],"geometries":42}`, nil, false},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2],"bbox":null}],"geometries":[]}`, nil, false},
		{testEPSG3857, `{"type":"Point","coordinates":[1,2]}`, []float64{2, 0, 1, 1}, false},
		{testEPSG3857, `{"type":"Point","coordinates":[1,2],"bbox":[2,0,1,1]}`, nil, false},
		{testEPSG3857, `{"type":"LineString","coordinates":[[1000000,2000000],[3000000,4000000]]}`, nil, true},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2]},{"type":"Point","coordinates":[3,4]}]}`, nil, true},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2,3]}]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[]}`, nil, true},
		{common.CRS84, `{"type":"LineString","coordinates":[]}`, nil, true},
		{common.CRS84, `{"type":"Polygon","coordinates":[]}`, nil, true},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[]}`, nil, true},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[]}]}`, nil, true},
		{common.CRS84, `{"type":"MultiPoint","coordinates":[[]]}`, nil, false},
		{common.CRS84, `{"type":"LineString","coordinates":[[1,2],[]]}`, nil, false},
		{common.CRS84, `{"type":"Polygon","coordinates":[[]]}`, nil, false},
		{common.CRS84, `{"type":"MultiPolygon","coordinates":[[[]]]}`, nil, false},
		{common.CRS84, `{"type":"GeometryCollection","geometries":[{"type":"MultiPoint","coordinates":[[]]}]}`, nil, false},
		{common.CRS84, `{"type":"GeometryCollection"}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[null,2]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":["1",2]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":[true,2]}`, nil, false},
		{common.CRS84, `{"type":"Point","coordinates":null}`, nil, false},
		{testEPSG3857, `{"type":"Point","coordinates":[1e400,2]}`, nil, false},
		{common.CRS84, `{"type":"Unknown","coordinates":[1,2]}`, nil, false},
	} {
		t.Run(tc.uri+tc.raw, func(t *testing.T) {
			feature := features.Feature{CRS: featureCRS(t, tc.uri), Geometry: json.RawMessage(tc.raw), BBox: tc.bbox}
			data, err := features.EncodeFeature(feature, 4096)
			if (err == nil) != tc.valid {
				t.Fatal(string(data), err)
			}
			if tc.valid && strings.Contains(string(data), `"crs"`) {
				t.Fatal("invented deprecated GeoJSON crs member", string(data))
			}
		})
	}
}

func TestGeometryWithoutDeclaredCRSRemainsOpaque(t *testing.T) {
	feature := features.Feature{Geometry: json.RawMessage(`{"type":"Point","coordinates":[1,2],"bbox":null}`)}
	if _, err := features.EncodeFeature(feature, 4096); err != nil {
		t.Fatal(err)
	}
}

func TestOutputGeometryNestingIsBounded(t *testing.T) {
	raw := `{"type":"Point","coordinates":[1,2]}`
	for range 40 {
		raw = `{"type":"GeometryCollection","geometries":[` + raw + `]}`
	}
	if _, err := features.EncodeFeature(features.Feature{CRS: featureCRS(t, common.CRS84), Geometry: json.RawMessage(raw)}, 65536); err == nil {
		t.Fatal("unbounded output geometry recursion")
	}
}
