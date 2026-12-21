package wfs_test

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/wfs"
)

func TestPublication(t *testing.T) {
	var queries []wfs.Query
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		queries = append(queries, q)
		if q.Hits {
			return wfs.Page{NumberMatched: 2}, nil
		}
		f := wfs.Feature{ID: "42.a", Geometry: json.RawMessage(`{"type":"Point","coordinates":[1,2]}`), Properties: map[string]json.RawMessage{"label": json.RawMessage(`"A & B"`)}}
		matched := uint64(2)
		if len(q.ResourceIDs) != 0 {
			matched = 1
		}
		if q.StartIndex > 0 {
			f.ID = "43"
		}
		return wfs.Page{NumberMatched: matched, Features: []wfs.Feature{f}}, nil
	})
	cfg.Collections = cfg.Collections[:1]
	cfg.Collections[0].Title = ""
	cfg.Collections[0].Publication = wfs.Publication{
		TypeName: "道路", FieldNames: map[string]string{"label": "路名"},
		FeatureIDPrefix: "roads", GeometryIDPrefix: "geom", PreserveEmptyTitle: true,
		CRS: "urn:ogc:def:crs:OGC::CRS84", OtherCRS: []string{"OGC:CRS84"},
	}
	cfg.OutputFormats = []string{wfs.GML32}
	cfg.PageEndpoint = "https://public.test/g/wfs?scope=a%26b"
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Collections[0].Publication.FieldNames["label"] = "mutated"
	cfg.Collections[0].Publication.OtherCRS[0] = "mutated"
	cfg.OutputFormats[0] = common.GeoJSON
	caps, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: parameters + "GetCapabilities"}, 200)
	assertContains(t, caps, "<wfs:Name>transport:道路</wfs:Name>", "<wfs:Title></wfs:Title>", "<wfs:DefaultCRS>urn:ogc:def:crs:OGC::CRS84", "<wfs:OtherCRS>OGC:CRS84")
	if strings.Contains(string(caps), common.GeoJSON) {
		t.Fatal(string(caps))
	}
	schema, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=transport:道路"}, 200)
	assertContains(t, schema, `name="道路"`, `name="路名"`)
	if strings.Contains(string(schema), "label") {
		t.Fatal("internal field alias leaked")
	}
	filter := `<f:Filter><f:PropertyIsNull><f:ValueReference>t:路名</f:ValueReference></f:PropertyIsNull></f:Filter>`
	data, _ := request(t, e, post(getRoadsXML+fesPrefix+` count="1"><wfs:Query typeNames="t:道路" srsName="OGC:CRS84">`+filter+`</wfs:Query></wfs:GetFeature>`), 200)
	assertContains(t, data, `<transport:道路 gml:id="roads.42.a"`, `gml:id="geom.roads.42.a.0"`, `srsName="urn:ogc:def:crs:OGC::CRS84"`, `<transport:路名>A &amp; B</transport:路名>`, "<gml:pos srsDimension=\"2\">1 2")
	var page struct {
		Next string `xml:"next,attr"`
	}
	if err := xml.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}
	next, err := url.Parse(page.Next)
	if err != nil || next.Host != "public.test" || next.Path != "/g/wfs" || next.Query().Get("scope") != "a&b" || next.Query().Get("SRSNAME") != "OGC:CRS84" {
		t.Fatal(page.Next, err)
	}
	q := next.Query()
	q.Del("scope")
	request(t, e, wfs.Input{Method: "GET", RawQuery: q.Encode()}, 200)
	if len(queries) != 2 || queries[0].CollectionID != "roads" || queries[0].Filter.Args[0].Property != "label" || queries[1].StartIndex != 1 || !reflect.DeepEqual(queries[0].Filter, queries[1].Filter) {
		t.Fatal(queries)
	}
	const alias = parameters + "GetFeature&TYPENAMES=transport:道路"
	for _, input := range []wfs.Input{
		{Method: "GET", RawQuery: parameters + "GetFeature&RESOURCEID=roads.42.a"},
		{Method: "GET", RawQuery: alias + "&FILTER=" + url.QueryEscape(`<f:Filter`+fesPrefix+`><f:ResourceId rid="roads.42.a"/></f:Filter>`)},
	} {
		request(t, e, input, 200)
		if got := queries[len(queries)-1].ResourceIDs; !reflect.DeepEqual(got, []string{"42.a"}) {
			t.Fatal(got)
		}
	}
	hits, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: alias + "&RESULTTYPE=hits"}, 200)
	assertContains(t, hits, `numberMatched="2"`, `numberReturned="0"`)
	if strings.Contains(string(hits), "next=") {
		t.Fatal(string(hits))
	}
	for _, raw := range []string{alias + "&OUTPUTFORMAT=application%2Fgeo%2Bjson", alias + "&SRSNAME=EPSG:4326", getRoads, alias + "&RESOURCEID=roads.invalid%2Fid"} {
		request(t, e, wfs.Input{Method: "GET", RawQuery: raw}, 400)
	}
	if len(queries) != 5 {
		t.Fatal("invalid request reached reader")
	}
}

func TestPublicationValidation(t *testing.T) {
	for i, change := range []func(*wfs.Config){
		func(c *wfs.Config) { c.Collections[0].Publication.TypeName = "1roads" },
		func(c *wfs.Config) { c.Collections[0].Publication.TypeName = "stations" },
		func(c *wfs.Config) { c.Collections[0].Publication.FieldNames = map[string]string{"label": "grade"} },
		func(c *wfs.Config) { c.Collections[0].Publication.FieldNames = map[string]string{"label": "geometry"} },
		func(c *wfs.Config) { c.Collections[0].Publication.FieldNames = map[string]string{"label": "x:y"} },
		func(c *wfs.Config) { c.Collections[0].Publication.FieldNames = map[string]string{"unknown": "xyz"} },
		func(c *wfs.Config) { c.Collections[0].Publication.CRS = common.CRS84h },
		func(c *wfs.Config) { c.Collections[0].Publication.OtherCRS = []string{"EPSG:3857"} },
		func(c *wfs.Config) { c.Collections[0].Publication.FeatureIDPrefix = "one.two" },
		func(c *wfs.Config) { c.Collections[0].Publication.FeatureIDPrefix = "f_stations" },
		func(c *wfs.Config) {
			c.Collections[0].Publication.FeatureIDPrefix = "duplicate"
			c.Collections[1].Publication.FeatureIDPrefix = "duplicate"
		},
		func(c *wfs.Config) {
			c.Collections[0].Publication.FeatureIDPrefix = "foo"
			c.Collections[1].Publication.GeometryIDPrefix = "foo"
		},
		func(c *wfs.Config) { c.Collections[0].Publication.GeometryIDPrefix = "a&b" },
		func(c *wfs.Config) { c.Collections[1].ID = "roads"; c.Collections[1].Publication.TypeName = "other" },
		func(c *wfs.Config) { c.OutputFormats = []string{wfs.GML32, "text/html"} },
		func(c *wfs.Config) { c.PageEndpoint = "https://example.test/?fIlTeR=bad" },
		func(c *wfs.Config) { c.PageEndpoint = "https://u:p@example.test/" },
	} {
		cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, nil })
		change(&cfg)
		if _, err := wfs.New(cfg); err == nil {
			t.Fatalf("accepted invalid publication %d", i)
		}
	}
}

func TestPublicationIDAndSize(t *testing.T) {
	for _, tc := range []struct {
		id  string
		max int
	}{{"illegal id", 0}, {"ok", 128}} {
		cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
			return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{{ID: tc.id}}}, nil
		})
		cfg.Collections[0].Publication.FeatureIDPrefix = "roads"
		cfg.MaxResponseBytes = tc.max
		e, err := wfs.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads}, 500)
	}
}

func TestPublishedFilterMapping(t *testing.T) {
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		if q.Filter.Args[0].Property != "label" || q.Filter.Operator != cql2.IsNull {
			t.Fatal(q)
		}
		return wfs.Page{}, nil
	})
	cfg.Collections[0].Publication.FieldNames = map[string]string{"label": "路名"}
	cfg.XMLFilter.ValueReference = func(context.Context, wfs.XMLReference) (string, error) { return "label", nil }
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for ref, status := range map[string]int{"路名": 200, "grade": 400} {
		request(t, e, post(getRoadsXML+fesPrefix+getRoadsQuery+`><f:Filter><f:PropertyIsNull><f:ValueReference>`+ref+`</f:ValueReference></f:PropertyIsNull></f:Filter></wfs:Query></wfs:GetFeature>`), status)
	}
}

func TestPageEndpointBudgets(t *testing.T) {
	for _, limit := range []string{"bytes", "fields"} {
		t.Run(limit, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 2}, nil
			})
			cfg.PageEndpoint = "https://example.test/roads?scope=public"
			if limit == "bytes" {
				cfg.Limits.MaxQueryBytes = len(getRoads) + len("&COUNT=1&STARTINDEX=1") + 3
			} else {
				cfg.Limits.MaxParameters = 6
			}
			e, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads + "&COUNT=1"}, 200)
			if strings.Contains(string(data), "next=") {
				t.Fatalf("published oversized continuation: %s", data)
			}
		})
	}
}

func BenchmarkPublication(b *testing.B) {
	for _, mode := range []string{"default", "aliases"} {
		b.Run(mode, func(b *testing.B) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				page := wfs.Page{Features: make([]wfs.Feature, 16), NumberMatched: 16}
				for i := range page.Features {
					f := fixtureFeature()
					f.ID = strconv.Itoa(i)
					page.Features[i] = f
				}
				return page, nil
			})
			if mode == "aliases" {
				cfg.Collections[0].Publication = wfs.Publication{FieldNames: map[string]string{"label": "路名", "grade": "等級"}, FeatureIDPrefix: "roads", GeometryIDPrefix: "geom"}
			}
			e, err := wfs.New(cfg)
			if err != nil {
				b.Fatal(err)
			}
			input := wfs.Input{Method: "GET", RawQuery: getRoads + "&COUNT=16"}
			b.ReportAllocs()
			for b.Loop() {
				plan, err := e.Handle(b.Context(), input)
				if err != nil {
					b.Fatal(err)
				}
				n, err := io.Copy(io.Discard, plan.Body)
				if err = plan.Finish(n, err); err != nil || plan.Status != 200 {
					b.Fatal(plan.Status, err)
				}
			}
		})
	}
}
