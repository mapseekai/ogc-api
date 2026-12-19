package wfs_test

import (
	"context"
	"encoding/xml"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/wfs"
)

const fesPrefix = ` xmlns:f="http://www.opengis.net/fes/2.0"`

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
