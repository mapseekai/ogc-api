package wfs_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/wfs"
)

func TestGeometryBindings(t *testing.T) {
	long := "10000000000000001111" + strings.Repeat("0", 781) + "e-800"
	// Both spellings represent 1e90000, outside the finite float64 range.
	z1 := "0." + strings.Repeat("0", 9999) + "1e100000"
	z2 := "0." + strings.Repeat("0", 10000) + "1e100001"
	for _, tc := range []struct {
		name      string
		value     string
		dimension int
		gml       string
		status    int
	}{
		{"multi-point", `{"type":"MultiPoint","coordinates":[[1,2],[3,4]]}`, 2, `<gml:MultiPoint`, 200},
		{"multi-curve", `{"type":"MultiLineString","coordinates":[[[1,2],[3,4]]]}`, 2, `<gml:curveMember>`, 200},
		{"multi-surface", `{"type":"MultiPolygon","coordinates":[[[[0,0],[0,1],[1,1],[0,0]]]]}`, 2, `<gml:surfaceMember>`, 200},
		{"collection", `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2]}]}`, 2, `<gml:geometryMember>`, 200},
		{"null", `null`, 2, `<transport:geometry xsi:nil="true"`, 200},
		{"height", `{"type":"Point","coordinates":[1,2,3]}`, 3, `<gml:pos srsDimension="3">1 2 3</gml:pos>`, 200},
		{"dimension mismatch", `{"type":"Point","coordinates":[1,2,3]}`, 2, "", 500},
		{"rounded longitude", `{"type":"Point","coordinates":[180.0000000000000001,1]}`, 2, "", 500},
		{"rounded latitude", `{"type":"Point","coordinates":[1,-90.0000000000000001]}`, 2, "", 500},
		{"rounded bbox", `{"type":"Point","coordinates":[1,1],"bbox":[0,1.0000000000000001,2,1]}`, 2, "", 500},
		{"long overflow", `{"type":"Point","coordinates":[` + z1 + `,1]}`, 2, "", 500},
		{"short overflow", `{"type":"Point","coordinates":[1e90000,1]}`, 2, "", 500},
		{"null ordinate", `{"type":"Point","coordinates":[1,null]}`, 2, "", 500},
		{"non-closed loop", `{"type":"Polygon","coordinates":[[[0,0],[0,1],[1,1],[1,0]]]}`, 2, "", 500},
		{"equivalent long endpoint", `{"type":"Polygon","coordinates":[[[1.0000000000000001111,1],[1,2],[2,2],[` + long + `,1]]]}`, 2, `<gml:posList srsDimension="2">1.0000000000000002 1 1 2 2 2 1.0000000000000002 1</gml:posList>`, 200},
		{"equivalent long start", `{"type":"Polygon","coordinates":[[[` + long + `,1],[1,2],[2,2],[1.0000000000000001111,1]]]}`, 2, `<gml:posList srsDimension="2">1.0000000000000002 1 1 2 2 2 1.0000000000000002 1</gml:posList>`, 200},
		{"closed spaced ring", `{"type":"Polygon","coordinates":[[ [1,1] , [1,2], [2,2], [10e-1,1.00] ]]}`, 2, `<gml:posList srsDimension="2">1 1 1 2 2 2 1 1</gml:posList>`, 200},
		{"null endpoint", `{"type":"Polygon","coordinates":[[null,[1,2],[2,2],[1,1]]]}`, 2, "", 500},
		{"empty endpoint", `{"type":"Polygon","coordinates":[[[1,1],[1,2],[2,2],[]]]}`, 2, "", 500},
		{"nonfinite equivalent heights", `{"type":"Polygon","coordinates":[[[1,1,` + z1 + `],[2,1,0],[2,2,0],[1,1,` + z2 + `]]]}`, 3, "", 500},
		{"rounded height", `{"type":"Polygon","coordinates":[[[1,1,1],[2,1,0],[2,2,0],[1,1,1.0000000000000001]]]}`, 3, "", 500},

		{"one line position", `{"type":"LineString","coordinates":[[1,2]]}`, 2, "", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				feature := fixtureFeature()
				feature.Geometry = json.RawMessage(tc.value)
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{feature}}, nil
			})
			cfg.Collections[0].Dimensions = tc.dimension
			engine, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads}, tc.status)
			if tc.gml != "" {
				assertContains(t, data, tc.gml)
			}
			request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&OUTPUTFORMAT=application%2Fgeo%2Bjson"}, tc.status)
		})
	}
}
