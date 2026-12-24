package wfs_test

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wfs"
)

const (
	appNS         = "https://example.test/schemas/transport"
	endpoint      = "https://example.test/ogc/wfs"
	parameters    = "SERVICE=WFS&VERSION=2.0.0&REQUEST="
	getRoads      = parameters + "GetFeature&TYPENAMES=transport:roads"
	getRoadsXML   = `<wfs:GetFeature xmlns:wfs="http://www.opengis.net/wfs/2.0" xmlns:t="https://example.test/schemas/transport" service="WFS" version="2.0.0"`
	getRoadsQuery = `><wfs:Query typeNames="t:roads"`
)

func TestExactNumberOutput(t *testing.T) {
	value := "1e400"
	cfg := fixtureConfig(func(_ context.Context, _ wfs.Query) (wfs.Page, error) {
		return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{{
			ID: "42", Properties: map[string]json.RawMessage{
				"exact": []byte(value), "special": []byte(`"NaN"`),
			},
		}}}, nil
	})
	cfg.Collections[0].Fields = []wfs.Field{
		{Name: "exact", Type: cql2.Number},
		{Name: "special", Type: cql2.String, FilterType: cql2.Number},
	}
	cfg.XMLFilter.ExactNumbers = true
	legacy, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, legacy, wfs.Input{Method: "GET", RawQuery: getRoads}, 500)
	cfg.Collections[0].Fields[0].ExactNumberOutput = true
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=transport:roads"}, 200)
	assertContains(t, schema, `name="exact" type="xsd:double"`, `name="special" type="xsd:string"`)
	for _, value = range []string{"1e400", "-1E-400", "9007199254740993.0123456789"} {
		body, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads}, 200)
		assertContains(t, body, "<transport:exact>"+value+"</transport:exact>", "<transport:special>NaN</transport:special>")
		data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: geoRoads}, 200)
		assertContains(t, data, `"exact":`+value, `"special":"NaN"`)
	}
	for _, value = range []string{"1e1025", strings.Repeat("9", 1025), "true", `"NaN"`, "1e"} {
		request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads}, 500)
	}
	cfg.Collections[0].Fields[1].ExactNumberOutput = true
	if _, err := wfs.New(cfg); err == nil {
		t.Fatal("non-numeric output accepted an exact numeric policy")
	}
}

func TestCustomFeatureException(t *testing.T) {
	t.Parallel()
	failure := owscore.Invalid("FILTER")
	failure.Cause = errors.New("private cloud trace")
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, failure })
	cfg.ExceptionPolicy = exception.Policy{Version: "1.1.0", Customize: func(m owscore.Meta, k owscore.Kind, d exception.Details) exception.Details {
		if m.Protocol != owscore.WFS || k != owscore.InvalidParameter || !d.IncludeLocator || d.Locator != "FILTER" {
			t.Errorf("%+v %+v", m, d)
		}
		d.Status = 422
		d.Code = "Legacy<&"
		d.IncludeLocator = false
		d.Message = "Check <field> & retry"
		d.ContentType = "text/xml"
		return d
	}}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, ct := request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads}, 422)
	p, err := wfs.EncodeException(failure, cfg.ExceptionPolicy)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(p.Body)
	if err = p.Finish(int64(len(body)), err); err != nil {
		t.Fatal(err)
	}
	if p.Status != 422 || ct != "text/xml" || p.Headers["Content-Type"] != ct || string(body) != string(data) || strings.Contains(string(data), "locator=") || strings.Contains(string(data), "private") {
		t.Fatal(p.Status, ct, string(data))
	}
	assertContains(t, data, `version="1.1.0"`, `exceptionCode="Legacy&lt;&amp;"`, "Check &lt;field&gt; &amp; retry")
	cfg.ExceptionPolicy.Customize = func(_ owscore.Meta, _ owscore.Kind, d exception.Details) exception.Details {
		d.Message = strings.Repeat("a", 65536)
		return d
	}
	if plan, err := wfs.EncodeException(failure, cfg.ExceptionPolicy); err == nil || plan != nil {
		t.Fatal("oversized report accepted")
	}
}

func TestTimestampPropertyPrecision(t *testing.T) {
	for _, tc := range []struct {
		value  string
		status int
	}{
		{"2026-10-14T01:00:00.1234567890+01:00", 200},
		{"2026-10-14T00:00:00.0000000009Z", 500},
		{"2026-10-14T00:00:00Z/..", 500},
	} {
		t.Run(tc.value, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				f := fixtureFeature()
				f.Properties["stamp"] = json.RawMessage(`"` + tc.value + `"`)
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{f}}, nil
			})
			cfg.Collections[0].Fields = append(cfg.Collections[0].Fields, wfs.Field{Name: "stamp", Type: cql2.Timestamp})
			e, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, format := range []string{"", "&OUTPUTFORMAT=application%2Fgeo%2Bjson"} {
				data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: getRoads + format}, tc.status)
				if tc.status == 200 && !strings.Contains(string(data), "2026-10-14T00:00:00.123456789Z") {
					t.Errorf("lost timestamp: %s", data)
				}
			}
		})
	}
}

func TestDiscoveryAndSchema(t *testing.T) {
	config := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("discovery called the reader")
		return wfs.Page{}, nil
	})
	engine, err := wfs.New(config)
	if err != nil {
		t.Fatal(err)
	}
	config.Collections[0].Fields[0].Name = "mutated"
	config.Collections[0].Bounds[0] = -20

	capabilities, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: "service=WFS&request=GetCapabilities&acceptVersions=1.1.0,2.0.0"}, 200)
	var caps struct {
		XMLName    xml.Name `xml:"http://www.opengis.net/wfs/2.0 WFS_Capabilities"`
		Version    string   `xml:"version,attr"`
		Operations []struct {
			Name string `xml:"name,attr"`
		} `xml:"OperationsMetadata>Operation"`
		Types []string `xml:"FeatureTypeList>FeatureType>Name"`
	}
	if err := xml.Unmarshal(capabilities, &caps); err != nil {
		t.Fatal(err)
	}
	if caps.Version != "2.0.0" || len(caps.Operations) != 3 || strings.Join(caps.Types, ",") != "transport:roads,transport:stations" {
		t.Fatalf("unexpected discovery: %#v", caps)
	}
	for i, op := range []string{"GetCapabilities", "DescribeFeatureType", "GetFeature"} {
		if caps.Operations[i].Name != op {
			t.Fatalf("operation %d = %q", i, caps.Operations[i].Name)
		}
	}
	assertContains(t, capabilities, endpoint, "<ows:LowerCorner>-2 -1</ows:LowerCorner>", "<wfs:Format>application/geo+json</wfs:Format>")

	for _, input := range []wfs.Input{
		{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=transport:roads"},
		post(`<wfs:DescribeFeatureType xmlns:wfs="http://www.opengis.net/wfs/2.0" xmlns:alias="https://example.test/schemas/transport" service="WFS" version="2.0.0"><wfs:TypeName>alias:roads</wfs:TypeName></wfs:DescribeFeatureType>`),
	} {
		data, _ := request(t, engine, input, 200)
		assertContains(t, data, `targetNamespace="`+appNS+`"`, `name="geometry" type="gml:GeometryPropertyType"`, `name="label" type="xsd:string"`, `name="grade" type="xsd:long"`,
			`name="`+wfs.XMLName("lane/side")+`" type="xsd:string"`, `name="`+wfs.XMLName("geometry")+`" type="xsd:string"`, `substitutionGroup="gml:AbstractFeature"`)
		if strings.Contains(string(data), `name="stations"`) {
			t.Fatalf("unselected schema present: %s", data)
		}
	}
	request(t, engine, post(`<wfs:GetCapabilities xmlns:wfs="http://www.opengis.net/wfs/2.0" xmlns:o="http://www.opengis.net/ows/1.1" service="WFS"><o:AcceptVersions><o:Version>2.0.0</o:Version></o:AcceptVersions></wfs:GetCapabilities>`), 200)
}

func TestFeaturePage(t *testing.T) {
	var received wfs.Query
	engine := fixture(t, func(_ context.Context, query wfs.Query) (wfs.Page, error) {
		received = query
		return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 5}, nil
	})
	data, contentType := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&startIndex=1&count=1"}, 200)
	if contentType != wfs.GML32 || received.CollectionID != "roads" || received.StartIndex != 1 || received.Count != 1 || received.Hits {
		t.Fatalf("%s: unexpected query: %#v", contentType, received)
	}
	var document struct {
		XMLName        xml.Name `xml:"http://www.opengis.net/wfs/2.0 FeatureCollection"`
		NumberMatched  int      `xml:"numberMatched,attr"`
		NumberReturned int      `xml:"numberReturned,attr"`
		Next           string   `xml:"next,attr"`
		Previous       string   `xml:"previous,attr"`
		Members        []struct {
			Road struct {
				ID       string `xml:"http://www.opengis.net/gml/3.2 id,attr"`
				Position string `xml:"geometry>Point>pos"`
				Label    string `xml:"label"`
				Grade    int    `xml:"grade"`
			} `xml:"https://example.test/schemas/transport roads"`
		} `xml:"http://www.opengis.net/wfs/2.0 member"`
	}
	if err := xml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if document.NumberMatched != 5 || document.NumberReturned != 1 || len(document.Members) != 1 ||
		!strings.Contains(document.Next, "STARTINDEX=2") || !strings.Contains(document.Previous, "STARTINDEX=0") {
		t.Fatalf("unexpected page: %#v", document)
	}
	road := document.Members[0].Road
	if road.ID == "" || road.Position != "-1.5 40.25" || road.Label != "A & B <East>" || road.Grade != 7 {
		t.Fatalf("unexpected GML feature: %#v", road)
	}
	assertContains(t, data, `<transport:`+wfs.XMLName("lane/side")+`>east`, `<transport:`+wfs.XMLName("geometry")+` xsi:nil="true"`)

	data, contentType = request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&COUNT=1&OUTPUTFORMAT=application%2Fgeo%2Bjson"}, 200)
	var geojson struct {
		NumberMatched  int `json:"numberMatched"`
		NumberReturned int `json:"numberReturned"`
		Features       []struct {
			ID         string         `json:"id"`
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(data, &geojson); err != nil {
		t.Fatal(err)
	}
	if contentType != "application/geo+json" || geojson.NumberMatched != 5 || geojson.NumberReturned != 1 || len(geojson.Features) != 1 ||
		geojson.Features[0].ID != road.ID || geojson.Features[0].Properties["lane/side"] != "east" || geojson.Features[0].Properties["grade"] != float64(7) {
		t.Fatalf("unexpected GeoJSON page: %s", data)
	}
}

func TestContinuationRespectsParameterLimit(t *testing.T) {
	cfg := fixtureConfig(func(_ context.Context, query wfs.Query) (wfs.Page, error) {
		return wfs.Page{Features: []wfs.Feature{fixtureFeature()}, NumberMatched: 2}, nil
	})
	for _, limit := range []int{4, 5} {
		cfg.Limits.MaxParameters = limit
		engine, err := wfs.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads}, 200)
		var page struct {
			Next string `xml:"next,attr"`
		}
		if err := xml.Unmarshal(body, &page); err != nil || (page.Next != "") != (limit == 5) {
			t.Fatalf("parameter limit %d, next %q, error %v", limit, page.Next, err)
		}
		if page.Next != "" {
			request(t, engine, wfs.Input{Method: "GET", RawQuery: strings.TrimPrefix(page.Next, endpoint+"?")}, 200)
		}
	}
}

func TestHitsAndEmptyResults(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		startIndex  uint64
		count       uint64
		hits        bool
		matched     uint64
	}{
		{"hits ignores paging", "&COUNT=1&STARTINDEX=40&RESULTTYPE=hits", 0, 0, true, 3},
		{"count zero", "&COUNT=0&STARTINDEX=1", 1, 0, false, 2},
		{"past end", "&COUNT=1&STARTINDEX=3", 3, 1, false, 3},
		{"no matches", "", 0, 2, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := fixture(t, func(_ context.Context, query wfs.Query) (wfs.Page, error) {
				if query.Count != tc.count || query.StartIndex != tc.startIndex || query.Hits != tc.hits {
					t.Fatalf("unexpected query: %#v", query)
				}
				return wfs.Page{NumberMatched: tc.matched}, nil
			})
			data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + tc.query + "&OUTPUTFORMAT=application%2Fgeo%2Bjson"}, 200)
			assertContains(t, data, `"numberReturned":0`, `"features":[]`)
		})
	}
}

func TestExceptionHidesProviderCause(t *testing.T) {
	private := errors.New("private SQL and file path")
	engine := fixture(t, func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, private })
	input := wfs.Input{Method: "GET", RawQuery: getRoads}
	plan, err := engine.Handle(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plan.Finish(0, nil) })
	if plan.Status != 500 || !errors.Is(plan.ProtocolError, private) {
		t.Fatalf("unexpected exception plan: %#v", plan)
	}
	data, err := io.ReadAll(plan.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), private.Error()) {
		t.Fatalf("private provider cause reached wire: %s", data)
	}
	assertContains(t, data, `xmlns:ows="http://www.opengis.net/ows/1.1"`, `version="2.0.0"`, `exceptionCode="NoApplicableCode"`)
}

func TestPreservedGeoJSONOverHTTP(t *testing.T) {
	first := preservedFeature("9007199254740993", `9007199254740993`)
	second := preservedFeature("road 7/主", `"road 7/主"`)
	var invalid atomic.Bool
	cfg := fixtureConfig(func(_ context.Context, query wfs.Query) (wfs.Page, error) {
		if query.Hits || query.Count == 0 {
			return wfs.Page{NumberMatched: 3}, nil
		}
		last := second
		if invalid.Load() {
			last.GeoJSON = []byte(strings.Replace(string(last.GeoJSON), `"grade":9007199254740993`, `"grade":9007199254740992`, 1))
		}
		return wfs.Page{Features: []wfs.Feature{first, last}, NumberMatched: 3}, nil
	})
	cfg.GeoJSON = wfs.GeoJSONOptions{PreserveFeatures: true, OmitLinks: true}
	server := startWFS(t, cfg)
	input := wfs.Input{Method: http.MethodGet, RawQuery: getRoads + "&OUTPUTFORMAT=application%2Fgeo%2Bjson"}
	data, media := requestHTTP(t, server, input, http.StatusOK)
	var page struct {
		Type           string            `json:"type"`
		Features       []json.RawMessage `json:"features"`
		NumberMatched  uint64            `json:"numberMatched"`
		NumberReturned int               `json:"numberReturned"`
		TimeStamp      time.Time         `json:"timeStamp"`
		Links          json.RawMessage   `json:"links"`
	}
	if err := json.Unmarshal(data, &page); err != nil || media != "application/geo+json" ||
		page.Type != "FeatureCollection" || len(page.Features) != 2 || page.NumberReturned != 2 ||
		page.NumberMatched != 3 || page.TimeStamp.IsZero() || page.Links != nil {
		t.Fatalf("unexpected GeoJSON page: %s (%v)", data, err)
	}
	assertContains(t, page.Features[0], `"id":9007199254740993`, `"grade":9007199254740993`, `"coordinates":[-1.5,40.25]`, `"source":"public"`)
	assertContains(t, page.Features[1], `"id":"road 7/主"`)

	for _, query := range []string{"&RESULTTYPE=hits", "&COUNT=0"} {
		input := wfs.Input{Method: http.MethodGet, RawQuery: input.RawQuery + query}
		data, _ := requestHTTP(t, server, input, http.StatusOK)
		assertContains(t, data, `"features":[]`, `"numberMatched":3`, `"numberReturned":0`)
	}
	invalid.Store(true)
	data, media = requestHTTP(t, server, input, http.StatusInternalServerError)
	var report struct {
		XMLName xml.Name `xml:"http://www.opengis.net/ows/1.1 ExceptionReport"`
	}
	if err := xml.Unmarshal(data, &report); err != nil || media != "application/xml" || strings.Contains(string(data), "FeatureCollection") {
		t.Fatalf("invalid late feature reached the response: %s (%v)", data, err)
	}
}

func TestPreservedGeoJSONValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		find  string
		value string
	}{
		{"wrong type", `"type":"Feature"`, `"type":"FeatureCollection"`},
		{"mismatched ID", `"id":9007199254740993`, `"id":9007199254740992`},
		{"non-scalar ID", `"id":9007199254740993`, `"id":true`},
		{"duplicate ID", `"id":9007199254740993`, `"id":0,"id":9007199254740993`},
		{"missing ID", `"id":9007199254740993,`, ""},
		{"mismatched geometry", `[-1.5,40.25]`, `[-1.6,40.25]`},
		{"missing geometry", `"geometry":{"coordinates":[-1.5,40.25],"type":"Point"},`, ""},
		{"wrong properties type", `"properties":{`, `"properties":[],"propertyArchive":{`},
		{"unknown property", `"grade":9007199254740993`, `"private":9007199254740993`},
		{"duplicate property", `"grade":9007199254740993`, `"grade":0,"grade":9007199254740993`},
		{"missing properties", `"properties":`, `"attributes":`},
		{"invalid bbox", `[-1.5,40.25,-1.5,40.25]`, `[-1.5,null,-1.5,40.25]`},
		{"conflicting CRS", `"source":"public"`, `"crs":null`},
		{"excessive depth", `"source":"public"`, `"source":` + strings.Repeat("[", 66) + "0" + strings.Repeat("]", 66)},
		{"invalid UTF-8", `"source":"public"`, "\"source\":\"\xff\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feature := preservedFeature("9007199254740993", `9007199254740993`)
			if !strings.Contains(string(feature.GeoJSON), tc.find) {
				t.Fatalf("fixture does not contain %s", tc.find)
			}
			feature.GeoJSON = []byte(strings.Replace(string(feature.GeoJSON), tc.find, tc.value, 1))
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{Features: []wfs.Feature{feature}, NumberMatched: 1}, nil
			})
			cfg.GeoJSON.PreserveFeatures = true
			engine, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&OUTPUTFORMAT=application%2Fgeo%2Bjson"}, 500)
			request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads}, 200)
		})
	}
}

func TestPreservedGeoJSONBudgets(t *testing.T) {
	first := preservedFeature("9007199254740993", `9007199254740993`)
	second := preservedFeature("second", `"second"`)
	rawBytes := len(first.GeoJSON) + len(second.GeoJSON)
	for _, tc := range []struct {
		name                  string
		maxFeature, maxPage   int
		limit, matched, count int
		status                int
	}{
		{"exact feature input budget", len(first.GeoJSON), 4096, 1, 2, 1, 200},
		{"single feature exceeds its budget", len(first.GeoJSON) - 1, 4096, 1, 1, 1, 500},
		{"collection envelope exceeds budget", len(first.GeoJSON), rawBytes + 2, 2, 2, 2, 500},
		{"both features fit", len(first.GeoJSON), 4096, 2, 2, 2, 200},
		{"provider exceeds requested count", 0, 4096, 1, 2, 2, 500},
		{"provider page exceeds total", 0, 4096, 2, 1, 2, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
				return wfs.Page{Features: []wfs.Feature{first, second}[:tc.count], NumberMatched: uint64(tc.matched)}, nil
			})
			cfg.GeoJSON = wfs.GeoJSONOptions{PreserveFeatures: true, MaxFeatureBytes: tc.maxFeature}
			cfg.MaxResponseBytes = tc.maxPage
			engine, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := request(t, engine, wfs.Input{Method: "GET", RawQuery: getRoads + "&OUTPUTFORMAT=application%2Fgeo%2Bjson&COUNT=" + strconv.Itoa(tc.limit)}, tc.status)
			if tc.name == "exact feature input budget" {
				assertContains(t, data, `"links":[`, "STARTINDEX=1")
			}
		})
	}
}

func TestGDALReadsWFS(t *testing.T) {
	if os.Getenv("OGC_TEST_GDAL") != "1" {
		t.Skip("set OGC_TEST_GDAL=1 to run the live ogrinfo check")
	}
	ogrinfo, err := exec.LookPath("ogrinfo")
	if err != nil {
		t.Fatal(err)
	}
	config := fixtureConfig(func(_ context.Context, query wfs.Query) (wfs.Page, error) {
		page := wfs.Page{NumberMatched: 2}
		for i := query.StartIndex; i < page.NumberMatched && uint64(len(page.Features)) < query.Count; i++ {
			feature := fixtureFeature()
			if i == 1 {
				feature.ID = "other road"
				feature.Geometry = json.RawMessage(`{"type":"LineString","coordinates":[[-1.5,40.25],[-0.5,41.25]]}`)
				feature.Properties["label"] = json.RawMessage(`"South road"`)
			}
			page.Features = append(page.Features, feature)
		}
		return page, nil
	})
	config.Collections = config.Collections[:1]
	config.DefaultCount = 1
	server := startWFS(t, config)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ogrinfo, "-ro", "-al", "WFS:"+server.URL, "transport:roads")
	cmd.Env = append(os.Environ(), "GDAL_HTTP_TIMEOUT=8", "OGR_WFS_PAGE_SIZE=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ogrinfo: %v\n%s", err, output)
	}
	assertContains(t, output,
		"using driver `WFS'", "Feature Count: 2", "A & B <East>", "South road", "grade (Integer64) = 7",
		wfs.XMLName("lane/side")+" (String) = east", "POINT (-1.5 40.25)", "LINESTRING (-1.5 40.25,-0.5 41.25)")
}

func startWFS(t *testing.T, cfg wfs.Config) *httptest.Server {
	t.Helper()
	var engine *wfs.Engine
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plan, err := engine.Handle(r.Context(), wfs.Input{Method: r.Method, RawQuery: r.URL.RawQuery, ContentType: r.Header.Get("Content-Type"), Body: r.Body})
		if err != nil {
			t.Error(err)
			http.Error(w, "WFS request failed", http.StatusInternalServerError)
			return
		}
		for key, value := range plan.Headers {
			w.Header().Set(key, value)
		}
		w.WriteHeader(plan.Status)
		n, err := io.Copy(w, plan.Body)
		if err := plan.Finish(n, err); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	cfg.Endpoint = "http://" + server.Listener.Addr().String()
	var err error
	engine, err = wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	server.Start()
	return server
}

func requestHTTP(t *testing.T, server *httptest.Server, input wfs.Input, status int) ([]byte, string) {
	t.Helper()
	url := server.URL
	if input.RawQuery != "" {
		url += "?" + input.RawQuery
	}
	req, err := http.NewRequestWithContext(t.Context(), input.Method, url, input.Body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", input.ContentType)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.Close(t, res.Body)
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("status = %d, want %d: %s (%v)", res.StatusCode, status, data, err)
	}
	return data, res.Header.Get("Content-Type")
}

func preservedFeature(id, rawID string) wfs.Feature {
	f := fixtureFeature()
	f.ID = id
	f.Properties["grade"] = []byte(`9007199254740993`)
	f.GeoJSON = []byte(`{"type":"Feature","id":` + rawID + `,"geometry":{"coordinates":[-1.5,40.25],"type":"Point"},` +
		`"properties":{"open":true,"label":"A \u0026 B \u003cEast\u003e","grade":9007199254740993,"lane/side":"east","geometry":null},` +
		`"bbox":[-1.5,40.25,-1.5,40.25],"source":"public"}`)
	return f
}

func fixture(t *testing.T, read wfs.Reader) *wfs.Engine {
	t.Helper()
	engine, err := wfs.New(fixtureConfig(read))
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func fixtureConfig(read wfs.Reader) wfs.Config {
	return wfs.Config{
		Endpoint: endpoint, Namespace: appNS, Prefix: "transport", Reader: read,
		DefaultCount: 2, MaxCount: 100,
		Collections: []wfs.Collection{
			{ID: "roads", Title: "Roads", Bounds: []float64{-2, -1, 3, 50}, Fields: []wfs.Field{
				{Name: "label", Type: cql2.String},
				{Name: "grade", Type: cql2.Integer},
				{Name: "lane/side", Type: cql2.String},
				{Name: "geometry", Type: cql2.String},
				{Name: "open", Type: cql2.Boolean},
			}},
			{ID: "stations"},
		},
	}
}

func fixtureFeature() wfs.Feature {
	return wfs.Feature{
		ID:       "road 7/主",
		Geometry: json.RawMessage(`{"type":"Point","coordinates":[-1.5,40.25]}`),
		Properties: map[string]json.RawMessage{
			"label":     json.RawMessage(`"A & B <East>"`),
			"grade":     json.RawMessage(`7`),
			"lane/side": json.RawMessage(`"east"`),
			"geometry":  json.RawMessage(`null`),
			"open":      json.RawMessage(`true`),
		},
	}
}

func request(t *testing.T, engine *wfs.Engine, input wfs.Input, status int) ([]byte, string) {
	t.Helper()
	plan, err := engine.Handle(t.Context(), input)
	if err != nil || plan == nil {
		t.Fatalf("unexpected plan %v: %v", plan, err)
	}
	data, err := io.ReadAll(plan.Body)
	if finishErr := plan.Finish(int64(len(data)), err); finishErr != nil {
		t.Fatal(finishErr)
	}
	if plan.Status != status {
		t.Fatalf("status = %d, want %d: %s (%v)", plan.Status, status, data, plan.ProtocolError)
	}
	return data, plan.Headers["Content-Type"]
}

func post(body string) wfs.Input {
	return wfs.Input{Method: "POST", ContentType: "application/xml", Body: strings.NewReader(body)}
}

func assertContains(t *testing.T, body []byte, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(string(body), part) {
			t.Fatalf("missing %q in %s", part, body)
		}
	}
}
