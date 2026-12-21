package wfs_test

import (
	"context"
	"encoding/base64"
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

func TestEncodedIDCollection(t *testing.T) {
	const collection = "123.道路"
	feature := fixtureFeature()
	public := "f_" + collection + "." + base64.RawURLEncoding.EncodeToString([]byte(feature.ID))
	var queries []wfs.Query
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		queries = append(queries, q)
		return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{feature}}, nil
	})
	cfg.Collections[0].Publication.EncodedIDCollection = collection
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads}, 200)
	assertContains(t, data, `gml:id="`+public+`"`, `gml:id="g_`+public+`.0"`)
	for _, input := range []wfs.Input{
		{Method: "GET", RawQuery: parameters + "GetFeature&RESOURCEID=" + url.QueryEscape(public)},
		post(getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:ResourceId rid="` + public + `"/></f:Filter></wfs:Query></wfs:GetFeature>`),
	} {
		request(t, e, input, 200)
		q := queries[len(queries)-1]
		if q.CollectionID != "roads" || !reflect.DeepEqual(q.ResourceIDs, []string{feature.ID}) {
			t.Fatal(q)
		}
	}
	for _, raw := range []string{getRoads + "&RESOURCEID=" + public + "=", getRoads + "&RESOURCEID=f_stations.YQ", parameters + "GetFeature&TYPENAMES=transport:stations&RESOURCEID=" + public} {
		request(t, e, wfs.Input{Method: "GET", RawQuery: raw}, 400)
	}
	if len(queries) != 3 {
		t.Fatal(queries)
	}
}

func TestEncodedIDCollisions(t *testing.T) {
	for _, tc := range []struct{ name, other, prefix string }{
		{"a:b", "", ""}, {"white space", "", ""}, {"stations", "", ""}, {"station-type", "", ""}, {"same", "same", ""}, {"id", "", "roads"},
	} {
		cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, nil })
		cfg.Collections[0].Publication = wfs.Publication{EncodedIDCollection: tc.name, FeatureIDPrefix: tc.prefix}
		cfg.Collections[1].Publication = wfs.Publication{TypeName: "station-type", EncodedIDCollection: tc.other}
		if _, err := wfs.New(cfg); err == nil {
			t.Fatal(tc)
		}
	}
}

func TestPageFilter(t *testing.T) {
	var calls int
	var got wfs.Query
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		got = q
		if q.StartIndex == 10 {
			return wfs.Page{}, nil
		}
		if q.Hits {
			return wfs.Page{NumberMatched: 3}, nil
		}
		return wfs.Page{NumberMatched: 3, Features: []wfs.Feature{fixtureFeature()}}, nil
	})
	cfg.PageEndpoint = "https://public.test/ogc?Tenant=roads"
	cfg.LowercasePageKeys = true
	cfg.FilterExtensions = []string{"cql_filter"}
	cfg.PageFilter = func(_ context.Context, q wfs.Query) (wfs.FilterExtension, error) {
		calls++
		if q.CollectionID != "roads" || q.Filter == nil || q.Filter.Operator != cql2.IsNull {
			t.Fatal(q)
		}
		text, err := cql2.EncodeText(*q.Filter, cql2.Options{Properties: map[string]cql2.Type{"label": cql2.String}})
		return wfs.FilterExtension{Name: "cql_filter", Value: text}, err
	}
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	const filter = `><f:Filter><f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:Filter></wfs:Query></wfs:GetFeature>`
	input := post(getRoadsXML + fesPrefix + ` count="1" startIndex="1"` + getRoadsQuery + filter)
	data, _ := request(t, engine, input, 200)
	var page struct {
		Next     string `xml:"next,attr"`
		Previous string `xml:"previous,attr"`
	}
	if err := xml.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}
	for offset, link := range map[string]string{"0": page.Previous, "2": page.Next} {
		u, err := url.Parse(link)
		if err != nil || u.Host != "public.test" {
			t.Fatal(link, err)
		}
		q := u.Query()
		if q.Get("Tenant") != "roads" || q.Get("startindex") != offset || q.Get("count") != "1" || q.Get("cql_filter") != "label IS NULL" || q.Has("filter") || q.Has("FILTER") || q.Get("typenames") != "transport:roads" {
			t.Fatal(q)
		}
		q.Del("Tenant")
		request(t, engine, wfs.Input{Method: "GET", RawQuery: q.Encode()}, 200)
		if got.Filter != nil || got.FilterExtension.Name != "CQL_FILTER" || got.FilterExtension.Value != "label IS NULL" || strconv.FormatUint(got.StartIndex, 10) != offset {
			t.Fatal(got)
		}
	}
	request(t, engine, post(getRoadsXML+fesPrefix+` startIndex="10"`+getRoadsQuery+filter), 200)
	request(t, engine, post(getRoadsXML+fesPrefix+` resultType="hits"`+getRoadsQuery+filter), 200)
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestMultilinePageFilter(t *testing.T) {
	const value = "label = 'East\nWest & +%2B'"
	var seen []wfs.Query
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		seen = append(seen, q)
		return wfs.Page{NumberMatched: 3, Features: []wfs.Feature{fixtureFeature()}}, nil
	})
	cfg.FilterExtensions = []string{"CQL_FILTER"}
	cfg.MultilineFilterExtensions = []string{"cql_filter"}
	cfg.PageFilter = func(_ context.Context, q wfs.Query) (wfs.FilterExtension, error) {
		// The host dialect uses a literal newline, unlike CQL2 Text's backslash escape.
		if q.Filter.Args[1].Literal.Text != "East\nWest & +%2B" {
			t.Fatal(q.Filter.Args[1].Literal)
		}
		return wfs.FilterExtension{Name: "cql_filter", Value: value}, nil
	}
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	const filter = `><f:Filter><f:PropertyIsEqualTo><f:ValueReference>label</f:ValueReference><f:Literal>East
West &amp; +%2B</f:Literal></f:PropertyIsEqualTo></f:Filter></wfs:Query></wfs:GetFeature>`
	data, _ := request(t, engine, post(getRoadsXML+fesPrefix+` count="1" startIndex="1"`+getRoadsQuery+filter), 200)
	var page struct {
		Previous string `xml:"previous,attr"`
		Next     string `xml:"next,attr"`
	}
	if err := xml.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{page.Previous, page.Next} {
		u, err := url.Parse(link)
		if err != nil || u.Query().Get("cql_filter") != value || strings.ContainsAny(link, "\r\n") || u.Query().Has("FILTER") {
			t.Fatal(link, err)
		}
		request(t, engine, wfs.Input{Method: "GET", RawQuery: u.RawQuery}, 200)
	}
	if len(seen) != 3 || seen[0].Filter == nil || seen[1].StartIndex != 0 || seen[2].StartIndex != 2 || seen[1].FilterExtension.Value != value || seen[2].FilterExtension.Value != value {
		t.Fatal(seen)
	}
}

func TestPageFilterValidation(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 2}, nil
	})
	cfg.FilterExtensions = []string{"cql_filter"}
	for _, ext := range []wfs.FilterExtension{
		{Name: "Next", Value: "https://untrusted.test"},
		{Name: "startindex", Value: "12"},
		{Name: "cql_filter", Value: ""},
		{Name: "cql_filter", Value: "   "},
		{Name: "cql_filter", Value: "bad\rname"},
		{Name: "cql_filter", Value: "A & B+#?"},
	} {
		cfg.PageFilter = func(context.Context, wfs.Query) (wfs.FilterExtension, error) { return ext, nil }
		e, err := wfs.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		status := 500
		if ext.Value == "A & B+#?" {
			status = 200
		}
		body, _ := request(t, e, post(getRoadsXML+fesPrefix+getRoadsQuery+`><f:Filter><f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:Filter></wfs:Query></wfs:GetFeature>`), status)
		if status == 200 {
			assertContains(t, body, `cql_filter=A+%26+B%2B%23%3F`)
		} else if strings.Contains(string(body), "gml:id") {
			t.Fatal(string(body))
		}
	}
	cfg.PageEndpoint = "https://public.test/?Cql_Filter=foo"
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("accepted fixed filter")
	}
}

func TestPageFilterBudget(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 2}, nil
	})
	cfg.FilterExtensions = []string{"cql_filter"}
	cfg.Limits.MaxQueryBytes = 512
	cfg.PageFilter = func(context.Context, wfs.Query) (wfs.FilterExtension, error) {
		return wfs.FilterExtension{Name: "cql_filter", Value: strings.Repeat("&", 180)}, nil
	}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := request(t, e, post(getRoadsXML+fesPrefix+getRoadsQuery+`><f:Filter><f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:Filter></wfs:Query></wfs:GetFeature>`), 200)
	if strings.Contains(string(body), "next=") {
		t.Fatal(string(body))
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
