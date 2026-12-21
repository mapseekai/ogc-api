package wfs_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wfs"
)

func TestStageAuthorization(t *testing.T) {
	ctx := t.Context()
	for _, extra := range []string{"&FILTER=%3Cbad", "&BBOX=bad", "&COUNT=-1", "&CQL_FILTER=x&FILTER=%3Cbad%2F%3E", "&CQL_FILTER=x&BBOX=1,2,3,4", "&CQL_FILTER=x&RESOURCEID=f_roads.b25l"} {
		for _, name := range []string{"private", "roads"} {
			s, err := wfs.Stage(ctx, wfs.Input{Method: "GET", RawQuery: parameters + "GetFeature&TYPENAMES=" + name + extra}, owscore.Limits{}, "cql_filter")
			if err != nil || s.Operation() != "GetFeature" || s.TypeNames()[0].Local != name {
				t.Fatal(name, extra, err)
			}
			if s.TypeNames()[0].Local == "private" {
				continue
			}
			if _, err := s.Validate(ctx); err == nil {
				t.Fatal(extra)
			}
		}
	}
	if _, err := (wfs.StagedRequest{}).Validate(ctx); err == nil {
		t.Fatal("validated empty stage")
	}
}

func TestStageExtension(t *testing.T) {
	ctx := t.Context()
	const value = "label = 'A+B & %2F'"
	input := wfs.Input{Method: "GET", RawQuery: getRoads + "&cql_filter=" + url.QueryEscape(value)}
	fields := []kvp.DecodedParameter{{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"}, {Name: "REQUEST", Value: "GetFeature"}, {Name: "TYPENAMES", Value: "transport:roads"}, {Name: "cQl_fIlTeR", Value: value}}
	rawSize := len(input.RawQuery)
	decodedSize := len(getRoads + "&cql_filter=" + value)
	if _, err := wfs.Stage(ctx, input, owscore.Limits{MaxQueryBytes: rawSize - 1}, "cql_filter"); err == nil {
		t.Fatal("raw budget")
	}
	if _, err := wfs.StageDecoded(ctx, fields, owscore.Limits{MaxQueryBytes: decodedSize - 1}, "CQL_FILTER"); err == nil {
		t.Fatal("decoded budget")
	}
	a, err := wfs.Stage(ctx, input, owscore.Limits{MaxQueryBytes: rawSize}, "cql_filter")
	if err != nil {
		t.Fatal(err)
	}
	d, err := wfs.StageDecoded(ctx, fields, owscore.Limits{MaxQueryBytes: decodedSize}, "CQL_FILTER")
	if err != nil {
		t.Fatal(err)
	}
	fields[4].Value = "changed"
	calls := 0
	expected := wfs.FilterExtension{Name: "CQL_FILTER", Value: value}
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		calls++
		if q.FilterExtension != expected || q.Filter != nil || q.CollectionID != "roads" {
			t.Fatal(q)
		}
		return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{{ID: "one"}}}, nil
	})
	strict, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.FilterExtensions = []string{"cql_filter"}
	e, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.FilterExtensions[0] = "other"
	for _, s := range []wfs.StagedRequest{a, d} {
		if s.FilterExtension() != expected {
			t.Fatal(s.FilterExtension())
		}
		p, err := s.Validate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		handleParsed(t, strict, p, 400)
		data := handleParsed(t, e, p, 200)
		assertContains(t, data, "CQL_FILTER="+url.QueryEscape(value))
	}
	cfg.FilterExtensions = []string{"CQL_FILTER"}
	cfg.Limits.MaxQueryBytes = rawSize - 1
	small, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Validate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	handleParsed(t, small, p, 414)
	request(t, strict, input, 400)
	request(t, e, input, 200)
	if calls != 3 {
		t.Fatal(calls)
	}
}

func TestStagePOST(t *testing.T) {
	ctx := t.Context()
	body := strings.NewReader(getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:ResourceId rid="f_roads.b25l"/></f:Filter></wfs:Query></wfs:GetFeature>`)
	s, err := wfs.Stage(ctx, wfs.Input{Method: "POST", ContentType: "application/xml", Body: body}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	body.Reset("unread")
	if s.Namespaces()["t"] != appNS || s.TypeNames()[0].Namespace != appNS || s.ResourceIDs()[0] != "f_roads.b25l" {
		t.Fatal(s.TypeNames(), s.ResourceIDs())
	}
	e := fixture(t, func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		if q.ResourceIDs[0] != "one" {
			t.Fatal(q)
		}
		return wfs.Page{}, nil
	})
	for range 2 {
		p, err := s.Validate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		handleParsed(t, e, p, 200)
	}
	if body.Len() != len("unread") {
		t.Fatal("reread")
	}
	bad, err := wfs.Stage(ctx, post(getRoadsXML+fesPrefix+getRoadsQuery+`><f:Filter/></wfs:Query></wfs:GetFeature>`), owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Validate(ctx); err == nil {
		t.Fatal("empty filter")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Validate(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestStageDeferredErrors(t *testing.T) {
	for _, extra := range []string{"&x=1&y=2", "&FILTER=%3C"} {
		s, err := wfs.Stage(t.Context(), wfs.Input{Method: "GET", RawQuery: getRoads + extra}, owscore.Limits{}, "x", "Y")
		if err != nil || s.FilterExtension().Name != "" {
			t.Fatal(err, s.FilterExtension())
		}
		for range 2 {
			_, err = s.Validate(t.Context())
			var cause *owscore.Error
			if !errors.As(err, &cause) || cause.Locator != "FILTER" {
				t.Fatal(err)
			}
			cause.Locator = "changed"
		}
	}
}

func TestStageExtensionNames(t *testing.T) {
	for _, names := range [][]string{{"filter"}, {"COUNT"}, {"SeCtIoNs"}, {"cql", "CQL"}, {"foo&bar"}, {""}} {
		cfg := fixtureConfig(nil)
		cfg.Reader = func(context.Context, wfs.Query) (wfs.Page, error) { t.Fatal("unexpected read"); return wfs.Page{}, nil }
		cfg.FilterExtensions = names
		if _, err := wfs.New(cfg); err == nil {
			t.Fatal(names)
		}
	}
	for _, raw := range []string{getRoads + "&x=1&X=2", getRoads + "&x=", getRoads + "&other=2", parameters + "GetCapabilities&x=1"} {
		if _, err := wfs.Stage(t.Context(), wfs.Input{Method: "GET", RawQuery: raw}, owscore.Limits{}, "X", "y"); err == nil {
			t.Fatal(raw)
		}
	}
}

func ExampleStage() {
	ctx := context.Background()
	s, err := wfs.Stage(ctx, wfs.Input{Method: "GET", RawQuery: "SERVICE=WFS&REQUEST=GetFeature&VERSION=2.0.0&TYPENAMES=roads&cql_filter=lanes%3D2"}, owscore.Limits{}, "cql_filter")
	if err != nil {
		fmt.Println(err)
		return
	}
	// The host chooses an authorized catalog before validating selectors.
	if s.Operation() != "GetFeature" || len(s.TypeNames()) != 1 || s.TypeNames()[0].Local != "roads" {
		return
	}
	p, err := s.Validate(ctx)
	fmt.Println(p.Operation(), s.FilterExtension().Name, s.FilterExtension().Value, err)
	// Output:
	// GetFeature CQL_FILTER lanes=2 <nil>
}
