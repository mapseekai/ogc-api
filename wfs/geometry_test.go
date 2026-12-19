package wfs_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mapseekai/ogc-api/wfs"
)

func TestGeometryBindings(t *testing.T) {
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
		{"null ordinate", `{"type":"Point","coordinates":[1,null]}`, 2, "", 500},
		{"non-closed loop", `{"type":"Polygon","coordinates":[[[0,0],[0,1],[1,1],[1,0]]]}`, 2, "", 500},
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
