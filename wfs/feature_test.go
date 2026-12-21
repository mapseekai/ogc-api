package wfs

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/cql2"
)

func TestGeoJSONOptionsWithFixedTimestamp(t *testing.T) {
	const query = "SERVICE=WFS&VERSION=2.0.0&REQUEST=GetFeature&TYPENAMES=roads&COUNT=1"
	const format = "&OUTPUTFORMAT=application%2Fgeo%2Bjson"
	const legacy = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"f_roads.b25l","geometry":null,"properties":{"grade":9007199254740993,"stamp":"2026-10-14T00:00:00Z"}}],"numberMatched":2,"numberReturned":1,"timeStamp":"2026-10-14T00:00:00Z"`
	const links = `,"links":[{"href":"https://example.test/wfs?COUNT=1\u0026OUTPUTFORMAT=application%2Fgeo%2Bjson\u0026REQUEST=GetFeature\u0026SERVICE=WFS\u0026STARTINDEX=1\u0026TYPENAMES=roads\u0026VERSION=2.0.0","rel":"next","type":"application/geo+json"}]}`
	cfg := Config{
		Endpoint: "https://example.test/wfs", Namespace: "https://example.test/roads",
		Collections: []Collection{{ID: "roads", Fields: []Field{{Name: "grade", Type: cql2.Integer}, {Name: "stamp", Type: cql2.Timestamp}}}},
		Reader:      func(context.Context, Query) (Page, error) { return Page{}, nil },
	}
	stamp := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	page := Page{NumberMatched: 2, Features: []Feature{{
		ID: "one",
		Properties: map[string]json.RawMessage{
			"grade": json.RawMessage(`9007199254740993`),
			"stamp": json.RawMessage(`"2026-10-14T01:00:00+01:00"`),
		},
		GeoJSON: json.RawMessage(`{"type":"Feature","id":"one","geometry":null,"properties":{"grade":9007199254740993,"stamp":"2026-10-14T01:00:00+01:00"}}`),
	}}}
	ctx := t.Context()
	encode := func(e *Engine, rawQuery string) []byte {
		t.Helper()
		parsed, err := Parse(ctx, Input{Method: http.MethodGet, RawQuery: rawQuery}, e.limits)
		if err != nil {
			t.Fatal(err)
		}
		req, err := e.bind(ctx, parsed)
		if err != nil {
			t.Fatal(err)
		}
		data, err := e.encodeFeatures(ctx, req, page, stamp)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	defaults, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := encode(defaults, query+format); string(got) != legacy+links {
		t.Fatalf("default GeoJSON differs at fixed timestamp: %s", got)
	}
	defaultGML := encode(defaults, query)

	cfg.GeoJSON.OmitLinks = true
	suppressed, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := encode(suppressed, query+format); string(got) != legacy+"}" {
		t.Fatalf("suppressing links also changed generated features: %s", got)
	}
	cfg.GeoJSON.PreserveFeatures = true
	preserved, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := encode(preserved, query+format)
	if !bytes.Contains(got, page.Features[0].GeoJSON) || strings.Contains(string(got), `"links"`) {
		t.Fatalf("GeoJSON did not preserve the original timestamp and feature: %s", got)
	}
	if got := encode(preserved, query); !bytes.Equal(got, defaultGML) {
		t.Fatalf("GeoJSON options changed GML at fixed timestamp:\ndefault %s\noptions %s", defaultGML, got)
	}
}
