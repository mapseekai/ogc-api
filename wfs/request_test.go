package wfs_test

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wfs"
)

const fesPrefix = ` xmlns:f="http://www.opengis.net/fes/2.0"`

func TestCrossingBBoxPaging(t *testing.T) {
	const window = "170,-1,-170,2"
	want := wfs.Query{CollectionID: "roads", Count: 1, BBox: []float64{170, -1, -170, 2}}
	var starts []uint64
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		starts = append(starts, q.StartIndex)
		want.StartIndex = q.StartIndex
		if !reflect.DeepEqual(q, want) {
			t.Fatalf("query = %+v, want %+v", q, want)
		}
		return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{{ID: strconv.FormatUint(q.StartIndex, 10)}}}, nil
	})
	cfg.AllowCrossingBBox = true
	cfg.PageEndpoint = "https://public.example.test/pages"
	cfg.LowercasePageKeys = true
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	first := wfs.Input{Method: "GET", RawQuery: getRoads + "&count=1&bbox=" + window}
	body, _ := request(t, engine, first, 200)
	for _, rel := range []string{"next", "previous"} {
		var page struct {
			Next     string `xml:"next,attr"`
			Previous string `xml:"previous,attr"`
		}
		if err := xml.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		link := page.Next
		if rel == "previous" {
			link = page.Previous
		}
		u, err := url.Parse(link)
		if err != nil || !strings.HasPrefix(link, cfg.PageEndpoint+"?") || u.Query().Get("bbox") != window {
			t.Fatalf("%s link = %q (%v)", rel, link, err)
		}
		if rel == "next" {
			cfg.Limits.MaxQueryBytes = len(u.RawQuery) - 1
		}
		body, _ = request(t, engine, wfs.Input{Method: "GET", RawQuery: u.RawQuery}, 200)
	}
	if !reflect.DeepEqual(starts, []uint64{0, 1, 0}) {
		t.Fatal(starts)
	}
	small, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = request(t, small, first, 200)
	if strings.Contains(string(body), ` next="`) {
		t.Fatal("oversized continuation")
	}
	cfg.PageEndpoint += "?bbox=" + window
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("fixed BBOX on page endpoint")
	}
}

func TestCrossingBBoxPolicy(t *testing.T) {
	ctx := t.Context()
	limits := owscore.Limits{}
	const window = "170,-1,-170,2,CRS:84"
	input := wfs.Input{Method: "GET", RawQuery: getRoads + "&BBOX=" + window}
	fields := []kvp.DecodedParameter{
		{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"}, {Name: "REQUEST", Value: "GetFeature"},
		{Name: "TYPENAMES", Value: "transport:roads"}, {Name: "BBOX", Items: strings.Split(window, ",")},
	}
	calls := 0
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		calls++
		if !reflect.DeepEqual(q.BBox, []float64{170, -1, -170, 2}) {
			t.Fatal(q.BBox)
		}
		return wfs.Page{}, nil
	})
	strict, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, strict, input, 400)
	if _, err := wfs.Parse(ctx, input, limits); err == nil {
		t.Fatal("Parse accepted crossing BBOX")
	}
	if _, err := wfs.ParseDecoded(ctx, fields, limits); err == nil {
		t.Fatal("ParseDecoded accepted crossing BBOX")
	}
	cfg.AllowCrossingBBox = true
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	opts := wfs.StageOptions{AllowCrossingBBox: true}
	raw, err := opts.Stage(ctx, input, limits)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := opts.StageDecoded(ctx, fields, limits)
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []wfs.StagedRequest{raw, decoded} {
		p, err := stage.Validate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		assertContains(t, handleParsed(t, strict, p, 400), `locator="BBOX"`)
		handleParsed(t, engine, p, 200)
	}
	for _, invalid := range []string{
		"181,-1,-170,2", "170,-1,-181,2", "170,2,-170,-1", "170,-91,-170,2",
		"170,-1,-170,91", "170,-1,-170,2,EPSG:4326", "170,-1,-170,2,0,1", "NaN,-1,-170,2",
	} {
		data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&BBOX=" + invalid}, 400)
		assertContains(t, data, `locator="BBOX"`)
	}
	if calls != 2 {
		t.Fatalf("Reader called %d times, want 2", calls)
	}
}

func TestTimestampFilterPrecision(t *testing.T) {
	var calls int
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		calls++
		if q.Filter == nil || q.Filter.Args[1].Literal.Text != "2026-10-14T00:00:00.000000001Z" {
			t.Errorf("unexpected filter: %+v", q.Filter)
		}
		return wfs.Page{}, nil
	})
	cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "stamp", Type: cql2.Timestamp})
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stamp  string
		status int
	}{
		{"2026-10-14T00:00:00.0000000001Z", 400},
		{"2026-10-14T00:00:00+24:00", 400},
		{"2026-10-14T01:00:00.0000000010+01:00", 200},
	} {
		filter := `<f:Filter><f:PropertyIsEqualTo><f:ValueReference>stamp</f:ValueReference><f:Literal>` + tc.stamp + `</f:Literal></f:PropertyIsEqualTo></f:Filter>`
		request(t, engine, post(getRoadsXML+fesPrefix+getRoadsQuery+`>`+filter+`</wfs:Query></wfs:GetFeature>`), tc.status)
	}
	if calls != 1 {
		t.Fatalf("Reader called %d times, want 1", calls)
	}
}

func TestFESQueriesAndXMLContinuation(t *testing.T) {
	filter := `<f:Filter>
  <f:And>` +
		`<f:PropertyIsGreaterThanOrEqualTo><f:ValueReference>t:grade</f:ValueReference><f:Literal>9223372036854775807</f:Literal></f:PropertyIsGreaterThanOrEqualTo>` +
		`<f:PropertyIsEqualTo matchCase="true" matchAction="Any"><f:ValueReference>t:` + wfs.XMLName("lane/side") + `</f:ValueReference><f:Literal> east &amp;
 west </f:Literal></f:PropertyIsEqualTo>` +
		`<f:Not><f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:Not></f:And></f:Filter>`
	var queries []wfs.Query
	engine := fixture(t, func(_ context.Context, query wfs.Query) (wfs.Page, error) {
		queries = append(queries, query)
		return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 2}, nil
	})
	data, _ := request(t, engine, post(getRoadsXML+fesPrefix+` count="1"`+getRoadsQuery+`>`+filter+`</wfs:Query></wfs:GetFeature>`), 200)
	var page struct {
		Next string `xml:"next,attr"`
	}
	if err := xml.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}
	next, err := url.Parse(page.Next)
	if err != nil || next.Scheme != "https" || next.Query().Get("STARTINDEX") != "1" {
		t.Fatalf("invalid continuation: %q (%v)", page.Next, err)
	}
	request(t, engine, wfs.Input{Method: "GET", RawQuery: next.RawQuery}, 200)
	standalone := strings.Replace(filter, `<f:Filter`, `<f:Filter`+fesPrefix, 1)
	request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&NAMESPACES=" + url.QueryEscape("xmlns(t,"+appNS+")") + "&FILTER=" + url.QueryEscape("("+standalone+")")}, 200)
	if len(queries) != 3 || queries[1].StartIndex != 1 || queries[1].Count != 1 || queries[1].CollectionID != "roads" || queries[0].Filter == nil {
		t.Fatalf("unexpected WFS queries: %#v", queries)
	}
	for _, query := range queries[1:] {
		if !reflect.DeepEqual(queries[0].Filter, query.Filter) {
			t.Fatalf("FES parse differs by binding: %#v vs %#v", queries[0].Filter, query.Filter)
		}
	}
	expr := queries[0].Filter
	if expr.Operator != cql2.And || len(expr.Args) != 3 || expr.Args[0].Operator != cql2.GreaterEqual ||
		expr.Args[0].Args[0].Property != "grade" || expr.Args[0].Args[1].Literal.Number != "9223372036854775807" ||
		expr.Args[1].Args[0].Property != "lane/side" || expr.Args[1].Args[1].Literal.Text != " east &\n west " ||
		expr.Args[2].Operator != cql2.Not || expr.Args[2].Args[0].Operator != cql2.IsNull {
		t.Fatalf("unexpected FES expression: %#v", expr)
	}
	options := cql2.Options{
		Properties:          map[string]cql2.Type{"grade": cql2.Integer, "lane/side": cql2.String, "label": cql2.String},
		QuotedPropertyNames: true,
	}
	text, err := cql2.EncodeText(*expr, options)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := cql2.Parse(text, cql2.Text, options)
	if err != nil || !reflect.DeepEqual(decoded, *expr) {
		t.Fatalf("FES round trip %q: %#v, %v", text, decoded, err)
	}
}

func TestResourceIDSelection(t *testing.T) {
	var received wfs.Query
	engine := fixture(t, func(_ context.Context, query wfs.Query) (wfs.Page, error) {
		received = query
		first, second := fixtureFeature(), fixtureFeature()
		second.ID = "second.id"
		return wfs.Page{Features: []wfs.Feature{first, second}, NumberMatched: 2}, nil
	})
	data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads}, 200)
	var page struct {
		Members []struct {
			ID string `xml:"http://www.opengis.net/gml/3.2 id,attr"`
		} `xml:"member>roads"`
	}
	if err := xml.Unmarshal(data, &page); err != nil || len(page.Members) != 2 {
		t.Fatalf("invalid feature response: %s (%v)", data, err)
	}
	first, second := page.Members[0].ID, page.Members[1].ID
	for _, input := range []wfs.Input{
		{Method: "GET", RawQuery: parameters + "GetFeature&RESOURCEID=" + first + "," + second + "," + first},
		post(getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:ResourceId rid="` + first + `"/><f:ResourceId rid="` + second + `"/></f:Filter></wfs:Query></wfs:GetFeature>`),
	} {
		request(t, engine, input, 200)
		if received.CollectionID != "roads" || received.Filter != nil || !reflect.DeepEqual(received.ResourceIDs, []string{"road 7/主", "second.id"}) {
			t.Fatalf("unexpected resource selector: %#v", received)
		}
	}
	request(t, engine, wfs.Input{Method: "GET", RawQuery: parameters + "GetFeature&TYPENAMES=stations&RESOURCEID=" + first}, 400)
}

func TestXMLFilterMappingOverHTTP(t *testing.T) {
	const fieldURI = "https://example.test/public?cfg=1&rev=2"
	const outerURI = "urn:example:outer"
	bindings := ` xmlns:a="urn:example:outer"`
	namespaces := "&NAMESPACES=" + url.QueryEscape("xmlns(a,"+outerURI+")")
	queries := make(chan wfs.Query, 2)
	nextQuery := func(t *testing.T) wfs.Query {
		t.Helper()
		select {
		case q := <-queries:
			return q
		default:
			t.Fatal("successful HTTP request skipped the Reader")
			return wfs.Query{}
		}
	}
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		queries <- q
		if q.Filter != nil {
			return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 2}, nil
		}
		return wfs.Page{}, nil
	})
	cfg.XMLFilter = wfs.XMLFilterMapping{
		ValueReference: func(_ context.Context, ref wfs.XMLReference) (string, error) {
			if ref.CollectionID == "roads" && ref.LocalName == "grade" {
				switch {
				case ref.NamespaceURI == fieldURI && ref.Text == " a:grade ":
					return "lane/side", nil
				case ref.NamespaceURI == outerURI && ref.Text == "a:grade":
					return "grade", nil
				}
			}
			return "", errors.New("invalid fixture reference")
		},
		ResourceID: func(_ context.Context, ref wfs.XMLReference) (wfs.MappedResourceID, error) {
			if ref.CollectionID == "roads" && ((ref.NamespaceURI == fieldURI && ref.LocalName == "road&7" && ref.Text == "a:road&7") ||
				(ref.NamespaceURI == outerURI && ref.LocalName == "duplicate")) {
				return wfs.MappedResourceID{CollectionID: "roads", ID: "road 7/主"}, nil
			}
			return wfs.MappedResourceID{}, errors.New("invalid fixture resource ID")
		},
	}
	server := startWFS(t, cfg)
	filter := `<f:Filter` + fesPrefix + `><f:And>
<f:PropertyIsEqualTo><f:ValueReference xmlns:a="https://example.test/public?cfg=1&amp;rev=2"> a:gr&#97;de </f:ValueReference><f:Literal>east</f:Literal></f:PropertyIsEqualTo>
<f:PropertyIsGreaterThan><f:ValueReference>a:grade</f:ValueReference><f:Literal>9007199254740993</f:Literal></f:PropertyIsGreaterThan>
</f:And></f:Filter>`
	data, _ := requestHTTP(t, server, post(getRoadsXML+bindings+` count="1"`+getRoadsQuery+`>`+filter+`</wfs:Query></wfs:GetFeature>`), 200)
	posted := nextQuery(t)
	requestHTTP(t, server, wfs.Input{Method: http.MethodGet, RawQuery: getRoads + "&COUNT=1" + namespaces + "&FILTER=" + url.QueryEscape(filter)}, 200)
	if got := nextQuery(t); !reflect.DeepEqual(got, posted) {
		t.Fatalf("mapped GET and POST differed: %#v vs %#v", got, posted)
	}
	if posted.CollectionID != "roads" || posted.Filter == nil || posted.Filter.Operator != cql2.And || len(posted.Filter.Args) != 2 ||
		posted.Filter.Args[0].Args[0].Property != "lane/side" || posted.Filter.Args[0].Args[1].Literal.Text != "east" ||
		posted.Filter.Args[1].Args[0].Property != "grade" || posted.Filter.Args[1].Args[0].PropertyType != cql2.Integer ||
		posted.Filter.Args[1].Args[1].Literal.Number != "9007199254740993" {
		t.Fatalf("unexpected mapped filter: %+v", posted.Filter)
	}
	var page struct {
		Next string `xml:"next,attr"`
	}
	if err := xml.Unmarshal(data, &page); err != nil || !strings.HasPrefix(page.Next, server.URL+"?") {
		t.Fatalf("invalid mapped continuation: %s (%v)", data, err)
	}
	requestHTTP(t, server, wfs.Input{Method: http.MethodGet, RawQuery: strings.TrimPrefix(page.Next, server.URL+"?")}, 200)
	if got := nextQuery(t); got.StartIndex != 1 || !reflect.DeepEqual(got.Filter, posted.Filter) {
		t.Fatalf("mapped continuation lost namespace scope: %#v", got)
	}
	filter = `<f:Filter` + fesPrefix + `>
<f:ResourceId xmlns:a="https://example.test/public?cfg=1&amp;rev=2" rid="a:road&amp;7"/>
<f:ResourceId rid="a:duplicate"/>
</f:Filter>`
	t.Run("resource ID bindings", func(t *testing.T) {
		for _, input := range []wfs.Input{
			post(getRoadsXML + bindings + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
			{Method: http.MethodGet, RawQuery: getRoads + namespaces + "&FILTER=" + url.QueryEscape(filter)},
		} {
			t.Run(input.Method, func(t *testing.T) {
				t.Parallel()
				requestHTTP(t, server, input, 200)
				got := nextQuery(t)
				if got.CollectionID != "roads" || got.Filter != nil || !reflect.DeepEqual(got.ResourceIDs, []string{"road 7/主"}) {
					t.Fatalf("unexpected mapped resource IDs: %#v", got)
				}
			})
		}
	})
	filter = `<f:Filter` + fesPrefix + `><f:ResourceId rid="unbound:road"/></f:Filter>`
	for _, input := range []wfs.Input{
		post(getRoadsXML + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
		{Method: http.MethodGet, RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)},
	} {
		data, media := requestHTTP(t, server, input, 400)
		assertContains(t, data, `<ows:ExceptionReport`, `locator="FILTER"`)
		if media != "application/xml" || len(queries) != 0 {
			t.Fatalf("failed HTTP request produced %q or reached the Reader", media)
		}
	}
}

func TestXMLFilterMappingRejections(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("invalid request called the Reader")
		return wfs.Page{}, nil
	})
	var calls int
	private := owscore.Fail(owscore.Internal, "PRIVATE", "private mapper cause")
	cfg.XMLFilter = wfs.XMLFilterMapping{
		ValueReference: func(_ context.Context, ref wfs.XMLReference) (string, error) {
			calls++
			switch ref.LocalName {
			case "unknown":
				return "unpublished", nil
			case "oversized":
				return strings.Repeat("x", 1025), nil
			case "fail":
				return "", private
			default:
				return "grade", nil
			}
		},
		ResourceID: func(_ context.Context, ref wfs.XMLReference) (wfs.MappedResourceID, error) {
			calls++
			switch ref.LocalName {
			case "other":
				return wfs.MappedResourceID{CollectionID: "stations", ID: "1"}, nil
			case "oversized":
				return wfs.MappedResourceID{CollectionID: "roads", ID: strings.Repeat("x", 1025)}, nil
			case "f_roads.YQ":
				return wfs.MappedResourceID{CollectionID: "roads", ID: "b"}, nil
			default:
				return wfs.MappedResourceID{}, private
			}
		},
	}
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, selector, locator string
		calls                   int
	}{
		{"unbound field", `<f:PropertyIsNull><f:ValueReference>unknown:label</f:ValueReference></f:PropertyIsNull>`, "FILTER", 0},
		{"undeclared field", `<f:PropertyIsNull><f:ValueReference>unknown</f:ValueReference></f:PropertyIsNull>`, "FILTER", 1},
		{"canonical field conflict", `<f:PropertyIsNull><f:ValueReference xmlns:a="https://example.test/schemas/transport">a:label</f:ValueReference></f:PropertyIsNull>`, "FILTER", 1},
		{"invalid literal after mapping", `<f:PropertyIsEqualTo><f:ValueReference>display</f:ValueReference><f:Literal>east</f:Literal></f:PropertyIsEqualTo>`, "FILTER", 1},
		{"oversized mapped field", `<f:PropertyIsNull><f:ValueReference>oversized</f:ValueReference></f:PropertyIsNull>`, "FILTER", 1},
		{"field mapping error", `<f:PropertyIsNull><f:ValueReference>fail</f:ValueReference></f:PropertyIsNull>`, "FILTER", 1},
		{"namespace conflict", `<f:PropertyIsNull><f:ValueReference xmlns:a="urn:one" xmlns:a="urn:two">a:display</f:ValueReference></f:PropertyIsNull>`, "XML", 0},
		{"unbound ID", `<f:ResourceId rid="unknown:id"/>`, "FILTER", 0},
		{"missing ID", `<f:ResourceId/>`, "FILTER", 0},
		{"cross-collection ID", `<f:ResourceId rid="other"/>`, "FILTER", 1},
		{"canonical ID conflict", `<f:ResourceId rid="f_roads.YQ"/>`, "FILTER", 1},
		{"canonical ID from another collection", `<f:ResourceId rid="f_stations.YQ"/>`, "FILTER", 0},
		{"oversized mapped ID", `<f:ResourceId rid="oversized"/>`, "FILTER", 1},
		{"ID mapping error", `<f:ResourceId rid="fail"/>`, "FILTER", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0
			filter := `<f:Filter` + fesPrefix + `>` + tc.selector + `</f:Filter>`
			for _, input := range []wfs.Input{
				post(getRoadsXML + getRoadsQuery + `>` + filter + `</wfs:Query></wfs:GetFeature>`),
				{Method: http.MethodGet, RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)},
			} {
				locator := tc.locator
				if input.Method == http.MethodGet {
					locator = "FILTER"
				}
				body, _ := request(t, engine, input, 400)
				assertContains(t, body, `exceptionCode="InvalidParameterValue"`, `locator="`+locator+`"`)
				if strings.Contains(string(body), private.Message) || strings.Contains(string(body), private.Locator) {
					t.Fatalf("mapper diagnostics leaked: %s", body)
				}
			}
			if calls != 2*tc.calls {
				t.Fatalf("mapper called %d times, want %d", calls, 2*tc.calls)
			}
		})
	}
	cfg.Limits.MaxQueryBytes = 128
	engine, err = wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	calls = 0
	request(t, engine, post(strings.Repeat("x", 129)), 413)
	request(t, engine, wfs.Input{Method: http.MethodGet, RawQuery: strings.Repeat("x", 129)}, 414)
	if calls != 0 {
		t.Fatalf("oversized input called mapper %d times", calls)
	}
}

func TestInvalidWFSRequests(t *testing.T) {
	engine := fixture(t, func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("invalid request reached provider")
		return wfs.Page{}, nil
	})
	for _, tc := range []struct {
		name, query, xml string
		status           int
		code, locator    string
	}{
		{name: "missing version", query: "SERVICE=WFS&REQUEST=GetFeature", code: "MissingParameterValue", locator: "VERSION"},
		{name: "version negotiation", query: "SERVICE=WFS&REQUEST=GetCapabilities&ACCEPTVERSIONS=1.1.0", code: "VersionNegotiationFailed"},
		{name: "transaction", query: parameters + "Transaction", status: 501, code: "OperationNotSupported", locator: "REQUEST"},
		{name: "locking", xml: `<wfs:LockFeature xmlns:wfs="http://www.opengis.net/wfs/2.0" service="WFS" version="2.0.0"/>`, status: 501, code: "OperationNotSupported", locator: "REQUEST"},
		{name: "duplicate count", query: getRoads + "&COUNT=1&count=1", locator: "QUERY"},
		{name: "count exceeds max", query: getRoads + "&COUNT=101", locator: "COUNT"},
		{name: "invalid unsigned offset", query: getRoads + "&STARTINDEX=-1", locator: "STARTINDEX"},
		{name: "unsupported result type", query: getRoads + "&RESULTTYPE=stats", locator: "RESULTTYPE"},
		{name: "two types in one query", query: parameters + "GetFeature&TYPENAMES=roads,stations", locator: "TYPENAMES"},
		{name: "other namespace", query: getRoads + "&NAMESPACES=" + url.QueryEscape("xmlns(transport,https://example.test/other)"), locator: "TYPENAMES"},
		{name: "other namespace in XML QName", xml: getRoadsXML + getRoadsQuery + ` xmlns:t="https://example.test/other"/></wfs:GetFeature>`, locator: "TYPENAMES"},
		{name: "unbound XML QName", xml: getRoadsXML + `><wfs:Query typeNames="missing:roads"/></wfs:GetFeature>`, locator: "TYPENAMES"},
		{name: "unknown filter reference", xml: getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:PropertyIsNull><f:ValueReference>unpublished</f:ValueReference></f:PropertyIsNull></f:Filter></wfs:Query></wfs:GetFeature>`, locator: "FILTER"},
		{name: "wrong filter namespace", xml: getRoadsXML + getRoadsQuery + `><f:Filter xmlns:f="http://www.opengis.net/ogc"><f:PropertyIsNull/></f:Filter></wfs:Query></wfs:GetFeature>`, locator: "FILTER"},
		{name: "wrong reference namespace", xml: getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:PropertyIsNull><f:ValueReference xmlns:t="https://example.test/other">t:label</f:ValueReference></f:PropertyIsNull></f:Filter></wfs:Query></wfs:GetFeature>`, locator: "FILTER"},
		{name: "integer literal overflow", xml: getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:PropertyIsEqualTo><f:ValueReference>grade</f:ValueReference><f:Literal>9223372036854775808</f:Literal></f:PropertyIsEqualTo></f:Filter></wfs:Query></wfs:GetFeature>`, locator: "FILTER"},
		{name: "multiple selectors", query: getRoads + "&RESOURCEID=abc&BBOX=-1,-2,3,4", locator: "FILTER"},
		{name: "out of bounds bbox", query: getRoads + "&BBOX=-181,-2,3,4", locator: "BBOX"},
		{name: "non-CRS84 read", query: getRoads + "&SRSNAME=EPSG:4326", locator: "SRSNAME"},
		{name: "old output format", query: getRoads + "&OUTPUTFORMAT=" + url.QueryEscape("application/gml+xml; version=3.1"), locator: "OUTPUTFORMAT"},
		{name: "DTD", xml: `<!DOCTYPE t [<!ENTITY a "x">]>` + getRoadsXML + getRoadsQuery + `/></wfs:GetFeature>`, locator: "XML"},
		{name: "depth limit", xml: getRoadsXML + `>` + strings.Repeat(`<n>`, 33) + strings.Repeat(`</n>`, 33) + `</wfs:GetFeature>`, locator: "XML"},
		{name: "multiple roots", xml: getRoadsXML + getRoadsQuery + `/></wfs:GetFeature><t/>`, locator: "XML"},
		{name: "repeated XML attribute", xml: getRoadsXML + ` service="WFS"` + getRoadsQuery + `/></wfs:GetFeature>`, locator: "XML"},
		{name: "spoofed schemalocation", xml: getRoadsXML + ` xmlns:i="https://example.test/other" i:schemaLocation="foo"` + getRoadsQuery + `/></wfs:GetFeature>`, locator: "XML"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := wfs.Input{Method: "GET", RawQuery: tc.query}
			if tc.xml != "" {
				input = post(tc.xml)
			}
			if tc.status == 0 {
				tc.status = 400
			}
			if tc.code == "" {
				tc.code = "InvalidParameterValue"
			}
			data, _ := request(t, engine, input, tc.status)
			var report struct {
				XMLName   xml.Name `xml:"http://www.opengis.net/ows/1.1 ExceptionReport"`
				Exception struct {
					Code    string `xml:"exceptionCode,attr"`
					Locator string `xml:"locator,attr"`
				} `xml:"http://www.opengis.net/ows/1.1 Exception"`
			}
			if err := xml.Unmarshal(data, &report); err != nil || report.Exception.Code != tc.code || report.Exception.Locator != tc.locator {
				t.Fatalf("invalid exception report: %s (%v) expected %s at %s", data, err, tc.code, tc.locator)
			}
		})
	}
}

func TestWFSRequestBudgets(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("unsupported transport request reached the reader")
		return wfs.Page{}, nil
	})
	cfg.Limits.MaxQueryBytes = 128
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, engine, wfs.Input{Method: "GET", RawQuery: strings.Repeat("x", 129)}, 414)
	request(t, engine, post(strings.Repeat("x", 129)), 413)
	request(t, engine, wfs.Input{Method: "POST", ContentType: "application/json", Body: strings.NewReader("{}")}, 415)
	request(t, engine, wfs.Input{Method: "PUT"}, 405)
}

func TestXMLNameMapping(t *testing.T) {
	names := []string{"", "ordinary", "3rd lane", "user:property", "geometry", "gml_id", "XMLPrefixed", "p_", "p_67656f6d65747279", "名称", "x\x01"}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		t.Run(strconv.Quote(name), func(t *testing.T) {
			wire := wfs.XMLName(name)
			if seen[wire] {
				t.Fatalf("colliding XML name %q", wire)
			}
			seen[wire] = true
			original, err := wfs.OriginalName(wire)
			if original != name || err != nil {
				t.Fatalf("failed round trip: %q -> %q -> %q (%v)", name, wire, original, err)
			}
		})
	}
	if _, err := wfs.OriginalName("p_6161"); err == nil {
		t.Fatal("accepted a noncanonical alias for an ordinary name")
	}
}
