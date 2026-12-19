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
	"strings"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/cql2"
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

func TestGDALReadsWFS(t *testing.T) {
	if os.Getenv("OGC_TEST_GDAL") != "1" {
		t.Skip("set OGC_TEST_GDAL=1 to run the live ogrinfo check")
	}
	ogrinfo, err := exec.LookPath("ogrinfo")
	if err != nil {
		t.Fatal(err)
	}
	var engine *wfs.Engine
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-ready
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
	config.Endpoint = server.URL
	config.Collections = config.Collections[:1]
	config.DefaultCount = 1
	engine, err = wfs.New(config)
	if err != nil {
		t.Fatal(err)
	}
	close(ready)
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
