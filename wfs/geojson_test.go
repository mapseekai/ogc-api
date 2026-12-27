package wfs_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wfs"
)

const geoRoads = getRoads + "&OUTPUTFORMAT=application%2Fgeo%2Bjson"

func TestRawGeoJSONRingClosure(t *testing.T) {
	for _, tc := range []struct {
		last   string
		z      bool
		status int
	}{
		{"1", false, 200}, {"1.0", false, 200}, {"10e-1", false, 200}, {"1.0000000000000001", false, 500}, {"1.01", false, 500},
		{"10e-1", true, 200}, {"1.0000000000000001", true, 500},
	} {
		t.Run(tc.last, func(t *testing.T) {
			raw := `{"type":"MultiPolygon","coordinates":[[[[0,0],[5,0],[5,5],[0,0]],[[1,1],[2,1],[2,2],[` + tc.last + `,1]]]]}`
			if tc.z {
				raw = `{"type":"Polygon","coordinates":[[[1,1,1],[2,1,0],[2,2,0],[1,1,` + tc.last + `]]]}`
			}
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{rawFeature("42", "42", raw, "{}")}}, nil
			})
			cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{AllowMixedDimensions: tc.z}
			engine, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: geoRoads}, tc.status)
			if tc.status == 200 {
				assertContains(t, data, raw)
			} else {
				assertContains(t, data, "NoApplicableCode")
			}
		})
	}
}

func TestRawGeoJSON(t *testing.T) {
	items := []wfs.Feature{
		rawFeature("42", "roads.42", `{"type":"Point","coordinates":[1,2]}`, `{"grade":9007199254740993}`),
		rawFeature("43", "roads.43", `{"type":"Point","coordinates":[1,2,3]}`, `{"grade":[42,9007199254740993]}`),
		rawFeature("44", "roads.44", "null", `{"label":"A&B"}`),
	}
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		page := wfs.Page{NumberMatched: 3}
		if !q.Hits {
			page.Features = items
		}
		return page, nil
	})
	cfg.GeoJSONID = roadID
	cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{AllowNullGeometry: true, AllowMixedDimensions: true, AllowArrayProperties: true}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	*cfg.GeoJSON.RawFeatures = wfs.RawFeaturePolicy{}
	data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + "&COUNT=3"}, 200)
	assertContains(t, data, `"id":"roads.42"`, `"grade":9007199254740993`, `"grade":[42,9007199254740993]`, `"coordinates":[1,2,3]`, `"geometry":null`, `"label":"A\u0026B"`, `"numberReturned":3`, `"numberMatched":3`)
	data, _ = request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + "&RESULTTYPE=hits"}, 200)
	assertContains(t, data, `"features":[]`, `"numberReturned":0`, `"numberMatched":3`)
	cfg.GeoJSON.PreserveFeatures = true
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted ambiguous input mode")
	}
}

func TestRawGeoJSONProjection(t *testing.T) {
	items := []wfs.Feature{
		rawFeature("42", "roads.42", `{"type":"Point","coordinates":[ ]}`, `{"big":9007199254740993,"tags":[1,2,3]}`),
		rawFeature("43", "roads.43", `{"type":"Point","coordinates":[1,2,3]}`, `{"tags":[1,null,3]}`),
	}
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		if q.Hits {
			return wfs.Page{NumberMatched: 2}, nil
		}
		if len(q.ResourceIDs) > 0 {
			if len(q.ResourceIDs) != 1 || q.ResourceIDs[0] != "42" {
				t.Fatalf("unexpected selection %v", q.ResourceIDs)
			}
			return wfs.Page{NumberMatched: 1, Features: items[:1]}, nil
		}
		return wfs.Page{NumberMatched: uint64(len(items)), Features: items}, nil
	})
	cfg.GeoJSONID = roadID
	cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{AllowArrayProperties: true, AllowEmptyPoint: true, AllowMixedDimensions: true}
	cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "tags", Type: cql2.String})
	cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
		"tags": {ArrayElementType: cql2.Integer},
		"big":  {Type: cql2.Integer},
	}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	clear(cfg.Collections[0].RawGeoJSONFields)
	data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
	assertContains(t, data, `"tags":[1,2,3]`, `"coordinates":[]`, `"coordinates":[1,2,3]`, `"tags":[1,null,3]`, `"numberReturned":2`)
	data, _ = request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + "&RESOURCEID=f_roads.NDI"}, 200)
	assertContains(t, data, `"id":"roads.42"`, `"big":9007199254740993`)
	data, _ = request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + "&RESULTTYPE=hits"}, 200)
	assertContains(t, data, `"features":[]`, `"numberMatched":2`, `"numberReturned":0`)

	schema, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=roads"}, 200)
	assertContains(t, schema, `name="tags" type="xsd:string"`)
	if strings.Contains(string(schema), `name="big"`) {
		t.Fatal("raw projection leaked into XSD")
	}
	items = []wfs.Feature{{ID: "42", Properties: map[string]json.RawMessage{"tags": []byte(`"abc"`)}}}
	data, _ = request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads}, 200)
	assertContains(t, data, `<transport:tags>abc</transport:tags>`)
	items[0].Geometry = []byte(`{"type":"Point","coordinates":[]}`)
	request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads}, 500)
}

func TestRawGeoJSONProjectionValidation(t *testing.T) {
	const point = `{"type":"Point","coordinates":[1,2]}`
	first := rawFeature("1", "1", point, `{"tags":[1]}`)
	var last wfs.Feature
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{first, last}}, nil
	})
	cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{AllowArrayProperties: true, AllowEmptyPoint: true}
	cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
		"tags": {ArrayElementType: cql2.Integer},
		"big":  {Type: cql2.Integer},
	}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, shape, properties string }{
		{"omitted shared field", point, `{"label":"secret"}`},
		{"undeclared field", point, `{"extra":null}`},
		{"scalar in array field", point, `{"tags":1}`},
		{"array in scalar field", point, `{"big":[]}`},
		{"array element", point, `{"tags":[1,"2"]}`},
		{"nested array", point, `{"tags":[[]]}`},
		{"null geometry", "null", "{}"},
		{"null coordinates", `{"type":"Point","coordinates":null}`, "{}"},
		{"malformed point", `{"type":"Point","coordinates":[1]}`, "{}"},
		{"empty line", `{"type":"LineString","coordinates":[]}`, "{}"},
		{"empty child", `{"type":"MultiPoint","coordinates":[[]]}`, "{}"},
		{"point with crs", `{"type":"Point","coordinates":[],"crs":null}`, "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			last = rawFeature("2", "2", tc.shape, tc.properties)
			data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 500)
			if strings.Contains(string(data), "tags") {
				t.Fatalf("partial page: %s", data)
			}
		})
	}
	last = rawFeature("2", "2", point, `{"tags":null}`)
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
	cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{}
	first = rawFeature("1", "1", point, "{}")
	last = rawFeature("2", "2", point, `{"grade":1}`)
	e, err = wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 500)
	last = rawFeature("2", "2", point, "{}")
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
}

func TestRawGeoJSONKinds(t *testing.T) {
	const point = `{"type":"Point","coordinates":[1,2]}`
	const properties = `{"doc":{"nested":{"n":9007199254740993}},"matrix":[[1,2],[3,4]],"exact":1e400,"special":"NaN"}`
	items := []wfs.Feature{
		rawFeature("1", "1", point, properties),
		rawFeature("2", "2", point, `{"doc":{"nested":[1.200E-400,null]},"matrix":[{"key":true}],"exact":false,"special":null}`),
	}
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		return wfs.Page{NumberMatched: 2, Features: items}, nil
	})
	cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{}
	cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
		"doc":     {JSONKind: wfs.JSONKindObject},
		"matrix":  {JSONKind: wfs.JSONKindArray},
		"exact":   {JSONKind: wfs.JSONKindScalar},
		"special": {JSONKind: wfs.JSONKindScalar},
	}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
	assertContains(t, data, properties, string(items[1].GeoJSON))
	items[1] = rawFeature("2", "2", point, `{"doc":null,"matrix":null,"exact":null}`)
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)

	matrix := func(depth int) string {
		return `{"matrix":` + strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth) + "}"
	}
	items[1] = rawFeature("2", "2", point, matrix(62))
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
	for _, tc := range []struct{ name, properties string }{
		{"undeclared", `{"extra":null}`},
		{"array as object", `{"doc":[]}`},
		{"object as array", `{"matrix":{}}`},
		{"string as array", `{"matrix":"[]"}`},
		{"object as scalar", `{"exact":{}}`},
		{"array as scalar", `{"special":[]}`},
		{"duplicate nested key", `{"doc":{"nested":[{"n":1,"\u006e":2}]}}`},
		{"invalid number", `{"exact":1e+}`},
		{"invalid special", `{"special":NaN}`},
		{"too deep", matrix(63)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items[1] = rawFeature("2", "2", point, tc.properties)
			data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 500)
			if strings.Contains(string(data), "9007199254740993") {
				t.Fatalf("partial page: %s", data)
			}
		})
	}

	items[1] = rawFeature("2", "2", point, properties)
	size := len(items[0].GeoJSON)
	cfg.GeoJSON.MaxFeatureBytes = size - 1
	e, err = wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 500)
	cfg.GeoJSON.MaxFeatureBytes = size
	cfg.MaxResponseBytes = size * 2
	e, err = wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 500)
}

func TestRawGeoJSONCombinedKinds(t *testing.T) {
	const point = `{"type":"Point","coordinates":[1,2]}`
	const object = `{"n":9007199254740993}`
	const array = `[[1],1e400]`
	const scalar = `1.200E-400`
	input := wfs.Input{Method: "GET", RawQuery: geoRoads + "&COUNT=4"}
	for _, tc := range []struct {
		kind     wfs.JSONKind
		accepted []string
		rejected string
	}{
		{wfs.JSONKindObjectOrArray, []string{object, array}, scalar},
		{wfs.JSONKindObjectOrScalar, []string{object, scalar}, array},
		{wfs.JSONKindArrayOrScalar, []string{array, scalar}, object},
		{wfs.JSONKindAny, []string{object, array, scalar}, ""},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			items := []wfs.Feature{rawFeature("0", "0", point, `{"doc":null}`)}
			for i, value := range tc.accepted {
				id := strconv.Itoa(i + 1)
				items = append(items, rawFeature(id, id, point, `{"doc":`+value+`}`))
			}
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{NumberMatched: uint64(len(items)), Features: items}, nil
			})
			cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{}
			cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{"doc": {JSONKind: tc.kind}}
			e, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, e, input, 200)
			for _, item := range items {
				assertContains(t, data, string(item.GeoJSON))
			}
			if tc.rejected != "" {
				items[0] = rawFeature("0", "0", point, `{"doc":`+tc.rejected+`}`)
				request(t, e, input, 500)
			}
		})
	}
}

func TestRawGeoJSONExtraField(t *testing.T) {
	const point = `{"type":"Point","coordinates":[1,2]}`
	const exact = `"big":9007199254740993`
	items := []wfs.Feature{
		rawFeature("1", "1", point, `{"doc":{},`+exact+`}`),
		rawFeature("2", "2", point, `{"label":"public","big":null}`),
	}
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		return wfs.Page{NumberMatched: 2, Features: items}, nil
	})
	cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{}
	cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
		"doc":   {JSONKind: wfs.JSONKindObject},
		"label": {Type: cql2.String},
	}
	cfg.Collections[0].RawGeoJSONExtraField = func(_ context.Context, name string) wfs.JSONKind {
		switch name {
		case "big":
			return wfs.JSONKindScalar
		case "invalid":
			return "any"
		case "doc", "label", "":
			t.Errorf("approval requested for %q", name)
			return wfs.JSONKindAny
		default:
			return ""
		}
	}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Collections[0].RawGeoJSONExtraField = nil
	input := wfs.Input{Method: "GET", RawQuery: geoRoads}
	data, _ := request(t, e, input, 200)
	assertContains(t, data, exact, `"big":null`)
	request(t, e, wfs.Input{Method: "GET", RawQuery: strings.Replace(geoRoads, "transport:roads", "transport:stations", 1)}, 500)
	schema, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=roads"}, 200)
	if strings.Contains(string(schema), `name="big"`) {
		t.Fatal("approved raw field leaked into XSD")
	}

	for _, tc := range []struct{ name, properties string }{
		{"unknown field", `{"private":null}`},
		{"invalid kind", `{"invalid":null}`},
		{"empty name", `{"":null}`},
		{"wrong approved kind", `{"big":[]}`},
		{"declared kind", `{"doc":[]}`},
		{"declared type", `{"label":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items[1] = rawFeature("2", "2", point, tc.properties)
			data, _ := request(t, e, input, 500)
			if strings.Contains(string(data), exact) {
				t.Fatalf("partial page: %s", data)
			}
		})
	}
}

func TestRawGeoJSONExtraFieldConfiguration(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, nil })
	cfg.Collections[0].RawGeoJSONExtraField = func(context.Context, string) wfs.JSONKind { return "" }
	cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{}
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted extra field approval without an explicit projection")
	}
	cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{}
	if _, err := wfs.New(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.GeoJSON.RawFeatures = nil
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted extra field approval without RawFeatures")
	}
}

func TestRawGeoJSONFieldDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		field  wfs.RawGeoJSONField
		policy *wfs.RawFeaturePolicy
	}{
		{"", wfs.RawGeoJSONField{Type: cql2.String}, &wfs.RawFeaturePolicy{}},
		{"missing type", wfs.RawGeoJSONField{}, &wfs.RawFeaturePolicy{}},
		{"invalid type", wfs.RawGeoJSONField{Type: cql2.GeometryType}, &wfs.RawFeaturePolicy{}},
		{"invalid elements", wfs.RawGeoJSONField{ArrayElementType: cql2.GeometryType}, &wfs.RawFeaturePolicy{AllowArrayProperties: true}},
		{"arrays disabled", wfs.RawGeoJSONField{ArrayElementType: cql2.String}, &wfs.RawFeaturePolicy{}},
		{"unknown kind", wfs.RawGeoJSONField{JSONKind: "any"}, &wfs.RawFeaturePolicy{}},
		{"kind and scalar", wfs.RawGeoJSONField{JSONKind: wfs.JSONKindScalar, Type: cql2.String}, &wfs.RawFeaturePolicy{}},
		{"kind and elements", wfs.RawGeoJSONField{JSONKind: wfs.JSONKindArray, ArrayElementType: cql2.String}, &wfs.RawFeaturePolicy{AllowArrayProperties: true}},
		{"kind without raw", wfs.RawGeoJSONField{JSONKind: wfs.JSONKindObject}, nil},
		{"raw disabled", wfs.RawGeoJSONField{Type: cql2.Integer}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, nil })
			cfg.GeoJSON.RawFeatures = tc.policy
			cfg.Collections[0].RawGeoJSONFields = map[string]wfs.RawGeoJSONField{tc.name: tc.field}
			if _, err := wfs.New(cfg); err == nil {
				t.Fatal("accepted invalid GeoJSON field configuration")
			}
		})
	}
}

func TestPreservedFeaturePublicID(t *testing.T) {
	for _, tc := range []struct {
		token, mapped string
		status        int
	}{
		{"42", "", 200}, {"42.0", "", 500}, {`"roads.42"`, "roads.42", 200},
		{"42", "roads.42", 500}, {"42.0", "42.0", 200}, {"42", "42.0", 500},
	} {
		t.Run(tc.token+"/"+tc.mapped, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{preservedFeature("42", tc.token)}}, nil
			})
			cfg.GeoJSON.PreserveFeatures = true
			if tc.mapped != "" {
				cfg.GeoJSONID = func(context.Context, string, string) (string, error) { return tc.mapped, nil }
			}
			e, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, tc.status)
		})
	}
}

func TestGeoJSONID(t *testing.T) {
	item := preservedFeature("42", `"roads.42"`)
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		if len(q.ResourceIDs) != 1 || q.ResourceIDs[0] != "42" {
			t.Fatalf("Reader IDs: %v", q.ResourceIDs)
		}
		return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{item}}, nil
	})
	cfg.GeoJSONID = roadID
	const selector = "&RESOURCEID=f_roads.NDI"
	for _, preserve := range []bool{false, true} {
		cfg.GeoJSON.PreserveFeatures = preserve
		e, err := wfs.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + selector}, 200)
		assertContains(t, data, `"id":"roads.42"`, `"grade":9007199254740993`)
		data, _ = request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads + selector}, 200)
		assertContains(t, data, `gml:id="f_roads.NDI"`)
	}
	cfg.GeoJSON = wfs.GeoJSONOptions{RawFeatures: &wfs.RawFeaturePolicy{AllowNullGeometry: true}}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	item = rawFeature("42", "roads.42", "null", "{}")
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + selector}, 200)
	item = rawFeature("43", "roads.43", "null", "{}")
	request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads + selector}, 500)
}

func TestRawGeoJSONNumericID(t *testing.T) {
	const raw = `{"type":"Feature","id":9007199254740993,"geometry":{"type":"Point","coordinates":[1,2,3]},"bbox":[1,2,3,1,2,3],"properties":{"grade":9007199254740993}}`
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{{ID: "9007199254740993", GeoJSON: []byte(raw)}}}, nil
	})
	cfg.GeoJSON = wfs.GeoJSONOptions{MaxFeatureBytes: len(raw), RawFeatures: &wfs.RawFeaturePolicy{AllowMixedDimensions: true}}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
	assertContains(t, data, raw)
}

func TestGeoJSONGeometryBounds(t *testing.T) {
	const point = `{"type":"Point","coordinates":[1,2],"bbox":[0,0,2,3]}`
	const wrong = `{"type":"Point","coordinates":[1,2],"bbox":[0,0,0,2,3,4]}`
	for _, tc := range []struct {
		name, geometry  string
		preserve, mixed bool
		status          int
	}{
		{"point", point, false, false, 200},
		{"point dimensions", wrong, false, false, 500},
		{"preserved", point, true, false, 200},
		{"preserved dimensions", wrong, true, false, 500},
		{"mixed mismatch", wrong, false, true, 500},
		{"mixed 3D", `{"type":"Point","coordinates":[1,2,3],"bbox":[0,0,0,2,3,4]}`, false, true, 200},
		{"mixed 3D wrong bbox", `{"type":"Point","coordinates":[1,2,3],"bbox":[0,0,2,3]}`, false, true, 500},
		{"child", `{"type":"GeometryCollection","geometries":[` + wrong + `]}`, false, false, 500},
		{"mixed 3D child", `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2,3],"bbox":[0,0,0,2,3,4]}],"bbox":[0,0,0,2,3,4]}`, false, true, 200},
		{"mixed 3D child mismatch", `{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[1,2,3],"bbox":[0,0,2,3]}]}`, false, true, 500},
		{"collection", `{"type":"GeometryCollection","geometries":[` + point + `],"bbox":[0,0,2,91]}`, false, false, 500},
		{"date line", `{"type":"Point","coordinates":[175,2],"bbox":[170,0,-170,3]}`, false, false, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := rawFeature("42", "42", tc.geometry, "{}")
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{item}}, nil
			})
			if tc.preserve {
				cfg.GeoJSON.PreserveFeatures = true
				item.Geometry = json.RawMessage(tc.geometry)
			} else {
				cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{AllowMixedDimensions: tc.mixed}
			}
			e, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, tc.status)
			if tc.status == 200 {
				assertContains(t, data, tc.geometry)
			} else {
				assertContains(t, data, "NoApplicableCode")
			}
		})
	}
}

func TestRawGeoJSONValidation(t *testing.T) {
	const pt = `{"type":"Point","coordinates":[1,2]}`
	first := rawFeature("1", "roads.1", pt, `{"label":"do-not-send"}`)
	valid := rawFeature("2", "roads.2", pt, "{}")
	for _, tc := range []struct {
		name   string
		last   wfs.Feature
		change func(*wfs.Config)
	}{
		{"mismatch", rawFeature("2", "other", pt, "{}"), nil},
		{"extra input", preservedFeature("2", `"roads.2"`), nil},
		{"hidden property", rawFeature("2", "roads.2", pt, `{"private":1}`), nil},
		{"duplicate key", rawFeature("2", "roads.2", pt, `{"grade":2,"grade":3}`), nil},
		{"empty Point disabled", rawFeature("2", "roads.2", `{"type":"Point","coordinates":[]}`, "{}"), func(c *wfs.Config) { c.GeoJSON.RawFeatures.AllowNullGeometry = true }},
		{"null disabled", rawFeature("2", "roads.2", "null", "{}"), nil},
		{"mixed disabled", rawFeature("2", "roads.2", `{"type":"Point","coordinates":[1,2,3]}`, "{}"), nil},
		{"mixed positions", rawFeature("2", "roads.2", `{"type":"LineString","coordinates":[[1,2],[3,4,5]]}`, "{}"), func(c *wfs.Config) { c.GeoJSON.RawFeatures.AllowMixedDimensions = true }},
		{"array disabled", rawFeature("2", "roads.2", pt, `{"grade":[2]}`), nil},
		{"array type", rawFeature("2", "roads.2", pt, `{"grade":["2"]}`), func(c *wfs.Config) { c.GeoJSON.RawFeatures.AllowArrayProperties = true }},
		{"invalid bbox", wfs.Feature{ID: "2", GeoJSON: []byte(strings.Replace(string(valid.GeoJSON), `"properties"`, `"bbox":[0,0,0,1,1,1],"properties"`, 1))}, nil},
		{"duplicate internal", first, nil},
		{"duplicate public", rawFeature("2", "roads.1", pt, "{}"), func(c *wfs.Config) {
			c.GeoJSONID = func(context.Context, string, string) (string, error) { return "roads.1", nil }
		}},
		{"alias of another ID", rawFeature("2", "f_roads.MQ", pt, "{}"), func(c *wfs.Config) {
			c.GeoJSONID = func(_ context.Context, collection, id string) (string, error) {
				if id == "2" {
					return "f_roads.MQ", nil
				}
				return collection + "." + id, nil
			}
		}},
		{"empty public ID", valid, func(c *wfs.Config) {
			c.GeoJSONID = func(context.Context, string, string) (string, error) { return "", nil }
		}},
		{"private mapping failure", valid, func(c *wfs.Config) {
			c.GeoJSONID = func(context.Context, string, string) (string, error) {
				return "", owscore.Fail(owscore.InvalidParameter, "id", "private message")
			}
		}},
		{"mapping error", valid, func(c *wfs.Config) {
			c.GeoJSONID = func(context.Context, string, string) (string, error) { return "", errors.New("private message") }
		}},
		{"feature budget", rawFeature("2", "roads.2", pt, `{"label":"&&&&&&&&&&"}`), func(c *wfs.Config) { c.GeoJSON.MaxFeatureBytes = len(first.GeoJSON) }},
		{"page budget", valid, func(c *wfs.Config) { c.MaxResponseBytes = len(first.GeoJSON) + len(valid.GeoJSON) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{first, tc.last}}, nil
			})
			cfg.GeoJSONID = roadID
			cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{}
			if tc.change != nil {
				tc.change(&cfg)
			}
			e, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: geoRoads}, 500)
			if strings.Contains(string(data), "do-not-send") || strings.Contains(string(data), "private message") {
				t.Fatal(string(data))
			}
		})
	}
}

func BenchmarkGeoJSONInput(b *testing.B) {
	for _, mode := range []string{"preserved", "raw"} {
		b.Run(mode, func(b *testing.B) {
			f := preservedFeature("42", `"42"`)
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{f}}, nil
			})
			if mode == "preserved" {
				cfg.GeoJSON.PreserveFeatures = true
			} else {
				cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{}
				f.Geometry = nil
				f.Properties = nil
			}
			e, err := wfs.New(cfg)
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				p, err := e.Handle(b.Context(), wfs.Input{Method: "GET", RawQuery: geoRoads})
				if err != nil {
					b.Fatal(err)
				}
				n, err := io.Copy(io.Discard, p.Body)
				if err = p.Finish(n, err); err != nil || p.Status != 200 {
					b.Fatal(p.Status, err)
				}
			}
		})
	}
}

func rawFeature(id, publicID, geometry, properties string) wfs.Feature {
	return wfs.Feature{ID: id, GeoJSON: json.RawMessage(`{"type":"Feature","id":"` + publicID + `","geometry":` + geometry + `,"properties":` + properties + `}`)}
}

func roadID(_ context.Context, collection, id string) (string, error) {
	return collection + "." + id, nil
}
