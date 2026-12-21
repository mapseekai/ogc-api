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
	for _, names := range [][]string{{"cql_filter", "CQL_FILTER"}, {"unknown"}, {"FILTER"}} {
		opts := wfs.StageOptions{FilterExtensions: []string{"cql_filter"}, WhitespaceFilterExtensions: names}
		if _, err := opts.Stage(t.Context(), wfs.Input{Method: "GET", RawQuery: getRoads}, owscore.Limits{}); err == nil {
			t.Fatalf("accepted invalid whitespace extension names %v", names)
		}
	}
}

func TestMultilineFilterExtensions(t *testing.T) {
	ctx := t.Context()
	const value = "label = 'A+B & %2F'\nAND label <> 'W\r\nest'"
	raw := getRoads + "&cql_filter=" + url.QueryEscape(value)
	in := wfs.Input{Method: "GET", RawQuery: raw}
	fields := []kvp.DecodedParameter{{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"}, {Name: "REQUEST", Value: "GetFeature"}, {Name: "TYPENAMES", Value: "transport:roads"}, {Name: "Cql_Filter", Value: value}}
	opts := wfs.StageOptions{FilterExtensions: []string{"cql_filter", "other"}, MultilineFilterExtensions: []string{"CQL_FILTER"}}
	a, err := opts.Stage(ctx, in, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := opts.StageDecoded(ctx, fields, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := opts.Stage(ctx, in, owscore.Limits{MaxQueryBytes: len(raw) - 1}); err == nil {
		t.Fatal("ignored raw query budget")
	}
	if _, err := opts.StageDecoded(ctx, fields, owscore.Limits{MaxQueryBytes: len(getRoads+"&cql_filter="+value) - 1}); err == nil {
		t.Fatal("ignored decoded query budget")
	}
	calls := 0
	cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
		calls++
		if q.FilterExtension.Name != "CQL_FILTER" || q.FilterExtension.Value != value {
			t.Fatal(q)
		}
		return wfs.Page{NumberMatched: 2, Features: []wfs.Feature{{ID: "one"}}}, nil
	})
	cfg.FilterExtensions = opts.FilterExtensions
	strict, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MultilineFilterExtensions = opts.MultilineFilterExtensions
	engine, err := wfs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MultilineFilterExtensions[0] = "other"
	for _, s := range []wfs.StagedRequest{a, b} {
		if s.FilterExtension().Value != value {
			t.Fatal(s.FilterExtension())
		}
		p, err := s.Validate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		handleParsed(t, strict, p, 400)
		data := handleParsed(t, engine, p, 200)
		assertContains(t, data, "CQL_FILTER="+url.QueryEscape(value))
	}
	request(t, strict, in, 400)
	request(t, engine, in, 200)
	for _, bad := range []string{
		raw + "&Cql_Filter=x", raw + "&BBOX=1,2,3,4", raw + "&other=x", raw + "&FILTER=%3Cbad%2F%3E",
		raw + "%00", raw + "%FF", raw + "%", getRoads + "&other=x%0Ay", getRoads + "&cql_filter=%0D%0A",
	} {
		request(t, engine, wfs.Input{Method: "GET", RawQuery: bad}, 400)
	}
	if calls != 3 {
		t.Fatal(calls)
	}
	for _, names := range [][]string{{"cql_filter", "CQL_FILTER"}, {"unknown"}, {"FILTER"}} {
		cfg.MultilineFilterExtensions = names
		opts.MultilineFilterExtensions = names
		if _, err := wfs.New(cfg); err == nil {
			t.Fatal(names)
		}
		if _, err := opts.Stage(ctx, in, owscore.Limits{}); err == nil {
			t.Fatal(names)
		}
	}
}

func TestWhitespaceFilterExtensions(t *testing.T) {
	opts := wfs.StageOptions{
		FilterExtensions:           []string{"cql_filter", "single_line", "strict"},
		MultilineFilterExtensions:  []string{"CQL_FILTER", "strict"},
		WhitespaceFilterExtensions: []string{"cql_filter", "SINGLE_LINE"},
	}
	for _, tc := range []struct {
		name, key, value string
		allowed          bool
	}{
		{"space and tab", "single_line", " \t", true},
		{"multiline whitespace", "cQl_FiLtEr", " \r\n\t", true},
		{"Unicode whitespace", "cql_filter", "\u00a0\u2003", true},
		{"empty", "cql_filter", "", false},
		{"line break without multiline", "single_line", "\r\n", false},
		{"multiline without whitespace", "strict", "\r\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			input := wfs.Input{Method: "GET", RawQuery: getRoads + "&" + tc.key + "=" + url.QueryEscape(tc.value)}
			fields := []kvp.DecodedParameter{
				{Name: "SERVICE", Value: "WFS"}, {Name: "VERSION", Value: "2.0.0"},
				{Name: "REQUEST", Value: "GetFeature"}, {Name: "TYPENAMES", Value: "transport:roads"},
				{Name: tc.key, Value: tc.value},
			}
			want := wfs.FilterExtension{Name: kvp.Key(tc.key), Value: tc.value}
			var calls int
			cfg := fixtureConfig(func(_ context.Context, q wfs.Query) (wfs.Page, error) {
				calls++
				if q.FilterExtension != want || q.Filter != nil {
					t.Fatalf("Reader received filter %#v, want %#v", q.FilterExtension, want)
				}
				return wfs.Page{NumberMatched: 1, Features: []wfs.Feature{{ID: "one"}}}, nil
			})
			cfg.FilterExtensions = opts.FilterExtensions
			cfg.MultilineFilterExtensions = opts.MultilineFilterExtensions
			strict, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			cfg.WhitespaceFilterExtensions = []string{"cql_filter", "SINGLE_LINE"}
			engine, err := wfs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			cfg.WhitespaceFilterExtensions[0] = "strict"
			for _, stage := range []struct {
				name string
				call func() (wfs.StagedRequest, error)
			}{
				{"raw", func() (wfs.StagedRequest, error) { return opts.Stage(ctx, input, owscore.Limits{}) }},
				{"decoded", func() (wfs.StagedRequest, error) { return opts.StageDecoded(ctx, fields, owscore.Limits{}) }},
			} {
				staged, err := stage.call()
				if !tc.allowed {
					var cause *owscore.Error
					if !errors.As(err, &cause) || cause.Kind != owscore.InvalidParameter {
						t.Fatalf("%s staging error = %v, want InvalidParameterValue", stage.name, err)
					}
					continue
				}
				if err != nil || staged.FilterExtension() != want {
					t.Fatalf("%s staged filter = %#v, want %#v (%v)", stage.name, staged.FilterExtension(), want, err)
				}
				parsed, err := staged.Validate(ctx)
				if err != nil {
					t.Fatal(err)
				}
				handleParsed(t, strict, parsed, 400)
				handleParsed(t, engine, parsed, 200)
			}
			request(t, strict, input, 400)
			if tc.allowed {
				request(t, engine, input, 200)
				if calls != 3 {
					t.Fatalf("Reader calls = %d, want 3", calls)
				}
			} else {
				request(t, engine, input, 400)
				if calls != 0 {
					t.Fatalf("Reader calls = %d, want 0", calls)
				}
			}
		})
	}
}

func TestStageDeferredQueryCount(t *testing.T) {
	ctx := t.Context()
	opts := wfs.StageOptions{DeferQueryCount: true}
	const first = getRoadsXML + fesPrefix + getRoadsQuery + `><f:Filter><f:ResourceId rid="f_roads.b25l"/></f:Filter></wfs:Query>`
	const end = `</wfs:GetFeature>`
	const multi = first + `<wfs:Query typeNames="t:private" xmlns:t="urn:private"/>` + end
	if _, err := wfs.Stage(ctx, post(multi), owscore.Limits{}); err == nil {
		t.Fatal("default accepted multiple queries")
	}
	engine := fixture(t, func(context.Context, wfs.Query) (wfs.Page, error) {
		t.Fatal("unexpected read")
		return wfs.Page{}, nil
	})
	request(t, engine, post(multi), 400)
	if _, err := opts.Stage(ctx, post(getRoadsXML+">"+end), owscore.Limits{}); err == nil {
		t.Fatal("accepted missing query")
	}
	if _, err := opts.Stage(ctx, post(multi), owscore.Limits{MaxQueryBytes: len(multi) - 1}); err == nil {
		t.Fatal("oversize body")
	}
	s, err := opts.Stage(ctx, post(multi), owscore.Limits{MaxQueryBytes: len(multi)})
	if err != nil {
		t.Fatal(err)
	}
	names := s.TypeNames()
	if len(names) != 2 || names[0].Local != "roads" || names[0].Namespace != appNS || names[1].Local != "private" || names[1].Namespace != "urn:private" || len(s.ResourceIDs()) != 0 {
		t.Fatal(names, s.ResourceIDs())
	}
	for range 2 {
		_, err := s.Validate(ctx)
		var cause *owscore.Error
		if !errors.As(err, &cause) || cause.Locator != "QUERY" {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{`<wfs:Other/>`, `<wfs:Query/>`, `<wfs:Query typeNames="t:b" unknown="x"/>`, `<wfs:Query typeNames="t:b"><f:Filter/><f:Filter/></wfs:Query>`, `<wfs:Query typeNames="t:b">`} {
		if _, err := opts.Stage(ctx, post(first+bad+end), owscore.Limits{}); err == nil {
			t.Fatal(bad)
		}
	}
	s, err = opts.Stage(ctx, post(first+end), owscore.Limits{})
	if err != nil || len(s.ResourceIDs()) != 1 {
		t.Fatal(s.ResourceIDs(), err)
	}
	if _, err := s.Validate(ctx); err != nil {
		t.Fatal(err)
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
