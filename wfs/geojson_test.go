package wfs_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wfs"
)

const geoRoads = getRoads + "&OUTPUTFORMAT=application%2Fgeo%2Bjson"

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
