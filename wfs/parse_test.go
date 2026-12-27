package wfs_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wfs"
)

func TestHandleKeepsLegacyValidationOrder(t *testing.T) {
	e := fixture(t, func(context.Context, wfs.Query) (wfs.Page, error) { t.Fatal("unexpected read"); return wfs.Page{}, nil })
	request(t, e, wfs.Input{Method: "GET", RawQuery: parameters + "GetCapabilities&ACCEPTFORMATS=application/xml,"}, 200)
	for _, tc := range []struct{ query, locator string }{
		{parameters + "GetFeature&TYPENAMES=private&COUNT=bad", "TYPENAMES"},
		{getRoads + "&COUNT=101&STARTINDEX=-1", "COUNT"},
		{getRoads + "&SRSNAME=other&BBOX=bad", "SRSNAME"},
	} {
		data, _ := request(t, e, wfs.Input{Method: "GET", RawQuery: tc.query}, 400)
		assertContains(t, data, `locator="`+tc.locator+`"`)
	}
}

func TestParseAndBind(t *testing.T) {
	ctx := t.Context()
	const filter = "<f:Filter" + fesPrefix + ">\n<f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull></f:Filter>"
	const uri = "xmlns(t," + appNS + ")"
	raw := parameters + "GetFeature&TYPENAMES=t:roads&NAMESPACES=" + url.QueryEscape(uri) + "&FILTER=" + url.QueryEscape(filter)
	a, err := wfs.Parse(ctx, wfs.Input{Method: "GET", RawQuery: raw}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	fields := []kvp.DecodedParameter{{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"}, {Name: "REQUEST", Value: "GetFeature"}, {Name: "TYPENAMES", Items: []string{"t:roads"}}, {Name: "NAMESPACES", Value: uri}, {Name: "FILTER", Value: filter}}
	d, err := wfs.ParseDecoded(ctx, fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	fields[3].Items[0] = "stations"
	body := strings.NewReader(getRoadsXML + getRoadsQuery + ">" + filter + "</wfs:Query></wfs:GetFeature>")
	x, err := wfs.Parse(ctx, wfs.Input{Method: "POST", ContentType: "application/xml", Body: body}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	body.Reset("invalid")
	var got []wfs.Query
	e := fixture(t, func(_ context.Context, q wfs.Query) (wfs.Page, error) { got = append(got, q); return wfs.Page{}, nil })
	for _, p := range []wfs.ParsedRequest{a, d, x, x} {
		if p.Operation() != "GetFeature" || !reflect.DeepEqual(p.TypeNames(), []wfs.TypeName{{Prefix: "t", Local: "roads", Namespace: appNS}}) || !strings.Contains(p.FilterXML(), "PropertyIsNull") || p.Namespaces()["t"] != appNS {
			t.Fatal(p.TypeNames(), p.Namespaces(), p.FilterXML())
		}
		p.TypeNames()[0].Local = "stations"
		p.Namespaces()["t"] = "urn:other"
		handleParsed(t, e, p, 200)
	}
	if len(got) != 4 || got[0].CollectionID != "roads" || got[0].Filter == nil {
		t.Fatalf("Reader got %+v", got)
	}
	for _, q := range got[1:] {
		if !reflect.DeepEqual(q, got[0]) {
			t.Fatalf("requests differ: %+v vs %+v", q, got[0])
		}
	}
	if body.Len() != len("invalid") {
		t.Fatal("body was read during execution")
	}
}

func TestParseSelectors(t *testing.T) {
	fields := []kvp.DecodedParameter{{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"}, {Name: "REQUEST", Value: "GetFeature"}, {Name: "TYPENAME", Value: "roads"}, {Name: "RESOURCEID", Items: []string{"f_roads.b25l", "f_roads.dHdv"}}}
	p, err := wfs.ParseDecoded(t.Context(), fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	p.ResourceIDs()[0] = "changed"
	if p.TypeNames()[0].Local != "roads" || !reflect.DeepEqual(p.ResourceIDs(), fields[4].Items) {
		t.Fatal(p.TypeNames(), p.ResourceIDs())
	}
	e := fixture(t, func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		if !reflect.DeepEqual(q.ResourceIDs, []string{"one", "two"}) {
			t.Fatal(q.ResourceIDs)
		}
		return wfs.Page{}, nil
	})
	handleParsed(t, e, p, 200)
	fields[4] = kvp.DecodedParameter{Name: "BBOX", Items: []string{"-1", "-2", "3", "4"}}
	p, err = wfs.ParseDecoded(t.Context(), fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	p.BBox()[0] = 42
	if !reflect.DeepEqual(p.BBox(), []float64{-1, -2, 3, 4}) {
		t.Fatal(p.BBox())
	}
	for _, extra := range []kvp.DecodedParameter{{Name: "bbox", Value: "0,0,3,4"}, {Name: "COUNT"}, {Name: "RESOURCEID", Value: "abc"}, {Name: "COUNT", Value: "-1"}, {Name: "REQUEST", Value: "GetFeature"}} {
		if _, err := wfs.ParseDecoded(t.Context(), append(fields, extra), owscore.Limits{}); err == nil {
			t.Fatalf("accepted %+v", extra)
		}
	}
	fields[4].Items = []string{"-1,-2", "3", "4"}
	if _, err := wfs.ParseDecoded(t.Context(), fields, owscore.Limits{}); err == nil {
		t.Fatal("split literal comma")
	}
}

func TestPOSTCancellationBetweenReads(t *testing.T) {
	for _, mode := range []string{"Parse", "Handle"} {
		t.Run(mode, func(t *testing.T) {
			e := fixture(t, func(context.Context, wfs.Query) (wfs.Page, error) {
				t.Fatal("canceled request reached the provider")
				return wfs.Page{}, nil
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			body := &cancelingBody{cancel: cancel}
			in := wfs.Input{Method: "POST", ContentType: "application/xml", Body: body}
			if mode == "Parse" {
				if _, err := wfs.Parse(ctx, in, owscore.Limits{}); !errors.Is(err, context.Canceled) {
					t.Errorf("parse error = %v", err)
				}
			} else {
				plan, err := e.Handle(ctx, in)
				if err != nil {
					t.Fatal(err)
				}
				if err := plan.Finish(0, nil); err != nil {
					t.Fatal(err)
				}
				if !errors.Is(plan.ProtocolError, context.Canceled) {
					t.Errorf("protocol error = %v", plan.ProtocolError)
				}
			}
			if body.reads != 1 || body.closed {
				t.Fatal("unexpected body access", body.reads, body.closed)
			}
		})
	}
}

func TestParsedExecutionChecks(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("unexpected Reader call")
		return wfs.Page{}, nil
	})
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	handleParsed(t, e, wfs.ParsedRequest{}, 400)
	for _, s := range []string{"&COUNT=101", "&RESOURCEID=f_stations.b25l", "&NAMESPACES=" + url.QueryEscape("xmlns(transport,https://other.test/ns)")} {
		p, err := wfs.Parse(t.Context(), wfs.Input{Method: "GET", RawQuery: getRoads + s}, owscore.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		handleParsed(t, e, p, 400)
	}
	raw := wfs.Input{Method: "GET", RawQuery: getRoads}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := wfs.Parse(ctx, raw, owscore.Limits{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	cfg.Limits.MaxQueryBytes = 16
	limited, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []wfs.Input{raw, post(getRoadsXML + getRoadsQuery + "/></wfs:GetFeature>")} {
		p, err := wfs.Parse(t.Context(), in, owscore.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		status := 414
		if in.Method == "POST" {
			status = 413
		}
		handleParsed(t, limited, p, status)
		plan, err := e.HandleParsed(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Status == 200 {
			t.Fatal("canceled request succeeded")
		}
		if err := plan.Finish(0, context.Canceled); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestParsedLimitsAndDiscovery(t *testing.T) {
	cfg := fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("discovery or invalid request reached Reader")
		return wfs.Page{}, nil
	})
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{parameters + "GetCapabilities", parameters + "DescribeFeatureType&TYPENAMES=roads,stations"} {
		p, err := wfs.Parse(t.Context(), wfs.Input{Method: "GET", RawQuery: q}, owscore.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		handleParsed(t, e, p, 200)
	}
	cfg.Limits.MaxParameters = 3
	limited, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fields := []kvp.DecodedParameter{{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"}, {Name: "REQUEST", Value: "GetFeature"}, {Name: "TYPENAMES", Value: "roads"}}
	for _, limits := range []owscore.Limits{cfg.Limits, {MaxQueryBytes: 8}} {
		if _, err := wfs.ParseDecoded(t.Context(), fields, limits); err == nil {
			t.Fatal("decoded budget exceeded")
		}
	}
	p, err := wfs.ParseDecoded(t.Context(), fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	handleParsed(t, limited, p, 414)
}

func TestParsedConcurrentReuse(t *testing.T) {
	input := post(getRoadsXML + ` count="1"` + fesPrefix + getRoadsQuery + `><f:Filter><f:ResourceId rid="f_roads.b25l"/><f:ResourceId rid="f_roads.dHdv"/></f:Filter></wfs:Query></wfs:GetFeature>`)
	p, err := wfs.Parse(t.Context(), input, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.ResourceIDs(), []string{"f_roads.b25l", "f_roads.dHdv"}) {
		t.Fatal(p.ResourceIDs())
	}
	e := fixture(t, func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		if !reflect.DeepEqual(q.ResourceIDs, []string{"one", "two"}) {
			return wfs.Page{}, errors.New("incorrect selection")
		}
		return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{{ID: "one"}}}, nil
	})
	for i := 0; i < 4; i++ {
		t.Run("reuse", func(t *testing.T) {
			t.Parallel()
			data := handleParsed(t, e, p, 200)
			assertContains(t, data, `next="`, "STARTINDEX=1", "FILTER=", "f_roads.b25l", "f_roads.dHdv")
		})
	}
}

func TestParseRejectsEmptySelectorItems(t *testing.T) {
	for _, input := range []wfs.Input{
		{Method: "GET", RawQuery: getRoads + "&RESOURCEID=f_roads.b25l, "},
		{Method: "GET", RawQuery: parameters + "DescribeFeatureType&TYPENAMES=roads,,stations"},
		{Method: "GET", RawQuery: parameters + "GetCapabilities&ACCEPTFORMATS=application/xml,"},
		post(getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:ResourceId rid=" "/></f:Filter></wfs:Query></wfs:GetFeature>`),
	} {
		if _, err := wfs.Parse(t.Context(), input, owscore.Limits{}); err == nil {
			t.Fatalf("accepted %+v", input)
		}
	}
}

func ExampleEngine_HandleParsed() {
	ctx := context.Background()
	req, err := wfs.Parse(ctx, wfs.Input{
		Method:   "GET",
		RawQuery: "SERVICE=WFS&VERSION=2.0.0&REQUEST=GetFeature&TYPENAMES=roads&RESULTTYPE=hits",
	}, owscore.Limits{})
	if err != nil {
		fmt.Println(err)
		return
	}
	// The host authorizes this collection before exposing its Reader.
	types := req.TypeNames()
	if req.Operation() != "GetFeature" || len(types) != 1 || types[0].Local != "roads" {
		return
	}
	engine, err := wfs.New(wfs.Config{
		Endpoint:    "https://example.test/wfs",
		Namespace:   "https://example.test/transport",
		Collections: []wfs.Collection{{ID: "roads"}},
		Reader: func(_ context.Context, q wfs.Query) (wfs.Page, error) {
			fmt.Println(q.CollectionID, q.Hits)
			return wfs.Page{NumberMatched: 12}, nil
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	plan, err := engine.HandleParsed(ctx, req)
	if err != nil {
		fmt.Println(err)
		return
	}
	n, err := io.Copy(io.Discard, plan.Body)
	if err := plan.Finish(n, err); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(plan.Status)
	// Output:
	// roads true
	// 200
}

func BenchmarkHandleParsedFilter(b *testing.B) {
	engine, err := wfs.New(fixtureConfig(func(context.Context, wfs.Query) (wfs.Page, error) { return wfs.Page{}, nil }))
	if err != nil {
		b.Fatal(err)
	}
	filter := `<f:Filter` + fesPrefix + `><f:And>` + strings.Repeat(`<f:PropertyIsNull><f:ValueReference>label</f:ValueReference></f:PropertyIsNull>`, 32) + `</f:And></f:Filter>`
	input := wfs.Input{Method: "GET", RawQuery: getRoads + "&FILTER=" + url.QueryEscape(filter)}
	ctx := b.Context()
	parsed, err := wfs.Parse(ctx, input, owscore.Limits{})
	if err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"Handle", "HandleParsed"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var plan *response.Plan
				var err error
				if name == "Handle" {
					plan, err = engine.Handle(ctx, input)
				} else {
					plan, err = engine.HandleParsed(ctx, parsed)
				}
				if err != nil {
					b.Fatal(err)
				}
				n, err := io.Copy(io.Discard, plan.Body)
				if err := plan.Finish(n, err); err != nil || plan.Status != 200 {
					b.Fatal(plan.Status, err)
				}
			}
		})
	}
}

type cancelingBody struct {
	cancel context.CancelFunc
	reads  int
	closed bool
}

func (b *cancelingBody) Read(p []byte) (int, error) {
	b.reads++
	if b.reads > 1 {
		return 0, errors.New("read after cancellation")
	}
	b.cancel()
	return copy(p, "<wfs:GetFeature"), nil
}

func (b *cancelingBody) Close() error { b.closed = true; return nil }

func handleParsed(t *testing.T, e *wfs.Engine, p wfs.ParsedRequest, status int) []byte {
	t.Helper()
	plan, err := e.HandleParsed(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(plan.Body)
	if err := plan.Finish(int64(len(data)), err); err != nil {
		t.Fatal(err)
	}
	if plan.Status != status {
		t.Fatalf("got %d, want %d: %s", plan.Status, status, data)
	}
	return data
}
