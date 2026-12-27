package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/adaptertest"
	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/coverages"
	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/maps"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
	"github.com/mapseekai/ogc-api/tiles"
)

func TestDatasetMapEncodedLayerLimit(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	calls := 0
	service := &maps.Service{Formats: []string{"image/png"}, Renderer: maps.RendererFunc(func(_ context.Context, r maps.Request) (maps.Result, error) {
		calls++
		if len(r.Layers) != 1 || r.Layers[0].ID != "a,b" {
			t.Fatal(r.Layers)
		}
		return maps.Result{Content: response.Bytes(r.Format, []byte("map")), Width: r.Width, Height: r.Height, BBox: r.BBox, CRS: r.CRS}, nil
	})}
	service.Limits.MaxLayers = 1
	c.Map = service
	c.Collections = []api.Collection{{Metadata: common.Collection{ID: "a,b"}, Map: service}}
	e := engine(t, c, 1)
	for _, tc := range []struct {
		raw    string
		status int
	}{{"a%2Cb", 200}, {"a,b", 400}, {"a%2Cb,a%2Cb", 400}} {
		status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/map", RawQuery: "collections=" + tc.raw})
		if status != tc.status || calls != 1 {
			t.Fatal(tc.raw, status, calls)
		}
	}
}

func TestConditionalDiscardOwnership(t *testing.T) {
	for _, path := range []string{"tiles/local/L00/0/0", "coverage"} {
		for _, mode := range []string{"error", "panic", "guarded error", "guarded panic"} {
			t.Run(path+"/"+mode, func(t *testing.T) {
				failure := errors.New("discard")
				var closes int
				source := strings.NewReader("tile")
				payload := func(media string) response.Payload {
					body := &conditionalCloseBody{Reader: source, close: func() error {
						closes++
						if strings.HasSuffix(mode, "panic") {
							panic(failure)
						}
						return failure
					}}
					if strings.HasPrefix(mode, "guarded") {
						return response.Stream(media, body, 4)
					}
					return response.Payload{ContentType: media, Body: body, Length: 4}
				}
				c := catalog(&memoryFeatures{}, tiles.ReaderFunc(func(context.Context, tiles.Request) (response.Payload, error) {
					return payload("application/vnd.mapbox-vector-tile"), nil
				}))
				c.Collections[0].Coverage = &coverages.Service{Formats: []string{"image/tiff"}, Axes: []string{"x"}, Reader: coverages.ReaderFunc(func(context.Context, coverages.Request) (response.Payload, error) { return payload("image/tiff"), nil })}
				e := engine(t, c, 1)
				func() {
					if strings.HasSuffix(mode, "panic") {
						defer func() {
							if recover() != failure {
								t.Error("missing discard panic")
							}
						}()
					}
					p, err := e.Handle(t.Context(), api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/" + path, IfNoneMatch: "*"})
					if err != nil {
						t.Fatal(err)
					}
					if err := p.Finish(0, nil); err != nil {
						t.Fatal(err)
					}
					if p.Status != 500 || !errors.Is(p.ProtocolError, failure) {
						t.Fatal(p.Status, p.ProtocolError)
					}
				}()
				st, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/"})
				if st != 200 || closes != 1 || source.Len() != 4 {
					t.Fatal(st, closes, source.Len())
				}
			})
		}
	}
}

func TestMapRoutesSelectOnlyExactResource(t *testing.T) {
	for _, setup := range []struct {
		name    string
		dataset bool
	}{{"collection only", false}, {"combined", true}} {
		t.Run(setup.name, func(t *testing.T) {
			var calls []string
			service := func(name string) *maps.Service {
				return &maps.Service{Formats: []string{"image/png"}, Renderer: maps.RendererFunc(func(_ context.Context, r maps.Request) (maps.Result, error) {
					calls = append(calls, name)
					return maps.Result{Content: response.Bytes("image/png", []byte(name)), Width: r.Width, Height: r.Height, BBox: r.BBox, CRS: r.CRS}, nil
				})}
			}
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.Collections[0].Map = service("collection")
			if setup.dataset {
				c.Map = service("dataset")
			}
			e := engine(t, c, 1)
			for _, tc := range []struct {
				path string
				want string
			}{
				{"/map", "dataset"},
				{"/collections/roads/map", "collection"},
				{"/%63ollections/roads/%6dap", "collection"},
				{"/collections/roads/map/extra", ""},
				{"/collections/roads/%6dap/extra/more", ""},
				{"/map/extra", ""},
			} {
				for _, method := range []string{"GET", "HEAD", "POST"} {
					t.Run(method+tc.path, func(t *testing.T) {
						calls = nil
						status, _, headers := read(t, e, api.Input{Method: method, EscapedPath: "/ogc" + tc.path})
						switch {
						case tc.want == "" || tc.want == "dataset" && !setup.dataset:
							if status != 404 || len(calls) != 0 {
								t.Fatalf("unknown route: status=%d calls=%v", status, calls)
							}
						case method == "POST":
							if status != 405 || headers["Allow"] != "GET, HEAD" || len(calls) != 0 {
								t.Fatalf("wrong method: status=%d calls=%v", status, calls)
							}
						default:
							if status != 200 || len(calls) != 1 || calls[0] != tc.want {
								t.Fatalf("want %s: status=%d calls=%v", tc.want, status, calls)
							}
						}
					})
				}
			}
		})
	}
}

func TestSharedRendererNotModifiedAcrossWMSAndAPIMaps(t *testing.T) {
	calls := 0
	renderer := maps.RendererFunc(func(_ context.Context, request maps.Request) (maps.Result, error) {
		calls++
		if request.Conditions.IfNoneMatch != `W/"v1"` || request.Conditions.AcceptEncoding != "gzip" {
			t.Fatal(request.Conditions)
		}
		return maps.Result{Content: response.Payload{State: response.NotModified, ContentEncoding: "gzip", Vary: "Authorization", Cache: response.Cache{ETag: `"v1"`, CacheControl: "private"}}}, nil
	})
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Collections[0].Map = &maps.Service{Renderer: renderer, Formats: []string{"image/png"}}
	c.Map = c.Collections[0].Map
	e := engine(t, c, 1)
	for _, path := range []string{"/ogc/map", "/ogc/collections/roads/map"} {
		status, data, headers := read(t, e, api.Input{Method: "GET", EscapedPath: path, IfNoneMatch: `W/"v1"`, AcceptEncoding: "gzip"})
		if status != 304 || len(data) != 0 || headers["Content-Length"] != "" || headers["Content-Bbox"] != "" || headers["Content-Crs"] != "" || headers["Content-Encoding"] != "gzip" || headers["ETag"] != `"v1"` || !strings.Contains(headers["Vary"], "Authorization") || !strings.Contains(headers["Vary"], "Accept-Encoding") {
			t.Fatal(status, string(data), headers)
		}
	}
	config, err := demo.Config("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	config.Handlers.GetMap = maps.WMS(renderer, config.Limits)
	legacy, err := server.New(config)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := legacy.Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMS, RawQuery: adaptertest.MapQuery("1.3.0"), IfNoneMatch: `W/"v1"`, AcceptEncoding: "gzip"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(plan.Body)
	finish := plan.Finish(int64(len(data)), err)
	if plan.Status != 304 || err != nil || finish != nil || len(data) != 0 || calls != 3 {
		t.Fatal(plan.Status, err, finish, calls)
	}
}

func TestMapErrorOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, query    string
		renderErr      error
		status, closes int
	}{
		{"output", "", nil, 500, 1},
		{"https output", "crs=" + url.QueryEscape("https://www.opengis.net/def/crs/OGC/1.3/CRS84"), nil, 500, 1},
		{"input", "bbox=0,100,1,101", nil, 400, 0},
		{"explicit", "", common.ErrForbidden, 403, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			closes := 0
			c.Collections[0].Map = &maps.Service{Formats: []string{"image/png"}, CRS: []string{common.CRS84, "https://www.opengis.net/def/crs/OGC/1.3/CRS84"}, Renderer: maps.RendererFunc(func(_ context.Context, r maps.Request) (maps.Result, error) {
				body := &conditionalCloseBody{Reader: strings.NewReader("map"), close: func() error { closes++; return nil }}
				return maps.Result{
					Content: response.Stream("image/png", body, 3), Width: r.Width, Height: r.Height,
					CRS: r.CRS, BBox: []float64{0, 100, 1, 101},
				}, tc.renderErr
			})}
			e := engine(t, c, 1)
			p, err := e.Handle(t.Context(), api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map", RawQuery: tc.query})
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(p.Body)
			if err := p.Finish(int64(len(data)), err); err != nil {
				t.Fatal(err)
			}
			if p.Status != tc.status || closes != tc.closes {
				t.Fatal(p.Status, closes, string(data))
			}
			if tc.status == 500 {
				var cause *common.Error
				if !errors.As(common.PublicError(p.ProtocolError).Cause, &cause) || cause.Status != 400 || strings.Contains(string(data), "bbox") {
					t.Fatal(p.ProtocolError, string(data))
				}
			}
		})
	}
}

func TestAPIMapsBodylessPolicyAndRevalidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		state     response.State
		condition string
		reject    bool
		status    int
	}{
		{"unconditional_not_modified", response.NotModified, "", false, 500},
		{"no_content_forbidden", response.NoContent, "*", false, 500},
		{"revoked_not_modified", response.NotModified, "*", true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.Collections[0].Map = &maps.Service{Formats: []string{"image/png"}, Renderer: maps.RendererFunc(func(_ context.Context, request maps.Request) (maps.Result, error) {
				return maps.Result{Content: response.Payload{State: tc.state}, Width: request.Width, Height: request.Height, BBox: request.BBox, CRS: request.CRS}, nil
			})}
			snapshot, err := api.NewSnapshot(c)
			if err != nil {
				t.Fatal(err)
			}
			checks := 0
			e, err := api.New(api.Config{Catalog: api.Static(snapshot), BeforeResponse: func(context.Context, api.Input) error { checks++; return common.ErrForbidden }})
			if err != nil {
				t.Fatal(err)
			}
			status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map", IfNoneMatch: tc.condition})
			if status != tc.status || (checks == 1) != tc.reject {
				t.Fatal(status, checks)
			}
		})
	}
}

func TestCoverageSubsetOrderBeforeReader(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	var calls int
	c.Collections[0].Coverage = &coverages.Service{Formats: []string{"image/tiff"}, Axes: []string{"x"}, Reader: coverages.ReaderFunc(func(_ context.Context, r coverages.Request) (response.Payload, error) {
		calls++
		if len(r.Subsets) != 1 || r.Subsets[0].Lower != "9007199254740992" || r.Subsets[0].Upper != "9007199254740993" {
			t.Errorf("unexpected subsets %v", r.Subsets)
		}
		return response.Bytes("image/tiff", []byte("coverage")), nil
	})}
	e := engine(t, c, 1)
	in := api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/coverage", RawQuery: "subset=x(9007199254740993:9007199254740992)"}
	if status, _, _ := read(t, e, in); status != 400 || calls != 0 {
		t.Fatalf("reversed interval status=%d calls=%d", status, calls)
	}
	in.RawQuery = "subset=x(9007199254740992:9007199254740993)"
	if status, _, _ := read(t, e, in); status != 200 || calls != 1 {
		t.Fatalf("valid interval status=%d calls=%d", status, calls)
	}
}

func TestMapAndCoverageEndToEnd(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	var rendered maps.Request
	c.Collections[0].Map = &maps.Service{Formats: []string{"image/png"}, Renderer: maps.RendererFunc(func(_ context.Context, request maps.Request) (maps.Result, error) {
		rendered = request
		return maps.Result{Content: response.Bytes("image/png", []byte("map")), Width: request.Width, Height: request.Height, BBox: request.BBox, CRS: request.CRS}, nil
	})}
	var covered coverages.Request
	c.Collections[0].Coverage = &coverages.Service{Formats: []string{"image/tiff"}, Axes: []string{"x"}, Properties: []string{"temperature"}, Schema: json.RawMessage(`{"type":"object"}`), Reader: coverages.ReaderFunc(func(_ context.Context, request coverages.Request) (response.Payload, error) {
		covered = request
		return response.Bytes("image/tiff", []byte("coverage")), nil
	})}
	e := engine(t, c, 8)
	status, data, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map", RawQuery: "bbox=0,0,10,10&width=100&height=100", IfNoneMatch: `"other"`, AcceptEncoding: "gzip"})
	if status != 200 || string(data) != "map" || rendered.Layers[0].ID != "roads" || headers["Content-Bbox"] != "0,0,10,10" || rendered.Conditions.IfNoneMatch != `"other"` || rendered.Conditions.AcceptEncoding != "gzip" || !strings.Contains(headers["Vary"], "Accept-Encoding") {
		t.Fatal(status, string(data), headers)
	}
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/coverage", RawQuery: "subset=x(1:2)&properties=temperature"})
	if status != 200 || string(data) != "coverage" || covered.Subsets[0].Axis != "x" || covered.CollectionID != "roads" {
		t.Fatal(status, string(data), covered)
	}
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/schema"})
	if status != 200 || !json.Valid(data) {
		t.Fatal(status, string(data))
	}
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/conformance"})
	if status != 200 || strings.Contains(string(data), "coverages") || strings.Contains(string(data), "maps-1") {
		t.Fatal("profile routes must not claim unimplemented conformance", string(data))
	}
}

func TestDatasetMapSelection(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	var rendered maps.Request
	service := &maps.Service{Formats: []string{"image/png"}, Renderer: maps.RendererFunc(func(_ context.Context, request maps.Request) (maps.Result, error) {
		rendered = request
		return maps.Result{Content: response.Bytes(request.Format, []byte("map")), Width: request.Width, Height: request.Height, BBox: request.BBox, CRS: request.CRS}, nil
	})}
	c.Map = service
	c.Collections[0].Map = service
	c.Collections = append(c.Collections, api.Collection{Metadata: common.Collection{ID: "buildings"}, Map: service}, api.Collection{Metadata: common.Collection{ID: "roads,buildings"}, Map: service})
	e := engine(t, c, 1)
	for _, tc := range []struct {
		query  string
		ids    []string
		status int
	}{
		{"", []string{"buildings", "roads", "roads,buildings"}, 200},
		{"collections=roads%2Cbuildings", []string{"roads,buildings"}, 200},
		{"%63ollections=roads%2cbuildings,roads", []string{"roads,buildings", "roads"}, 200},
		{"collections=" + url.QueryEscape("https://example.test/ogc/collections/roads%2Cbuildings"), []string{"roads,buildings"}, 200},
		{"collections=roads%2Cbuildings,roads%2Cbuildings", nil, 400},
		{"collections=roads,,buildings", nil, 400},
		{"collections=roads,buildings", []string{"roads", "buildings"}, 200},
		{"collections=" + url.QueryEscape("https://example.test/ogc/collections/roads"), []string{"roads"}, 200},
		{"collections=missing", nil, 400}, {"collections=", nil, 400},
		{"collections=roads,roads", nil, 400},
		{"collections=" + url.QueryEscape("https://other.test/collections/roads"), nil, 400},
		{"unknown=1", nil, 400},
	} {
		status, data, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/map", RawQuery: tc.query})
		if status != tc.status {
			t.Fatal(tc.query, status, string(data))
		}
		if status == 200 {
			var ids []string
			for _, layer := range rendered.Layers {
				ids = append(ids, layer.ID)
			}
			if !reflect.DeepEqual(ids, tc.ids) || headers["Content-Bbox"] != "-180,-90,180,90" || headers["Content-Crs"] != "" {
				t.Fatal(tc.query, ids, headers)
			}
		} else if !strings.Contains(string(data), "InvalidParameterValue") {
			t.Fatal(string(data))
		}
	}
	decoded := url.Values{"collections": {"roads,buildings"}}
	status, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/map", DecodedQuery: &decoded})
	if status != 200 || len(rendered.Layers) != 2 || rendered.Layers[0].ID != "roads" || rendered.Layers[1].ID != "buildings" {
		t.Fatal(status, rendered.Layers)
	}
	status, _, headers := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/map"})
	if status != 405 || headers["Allow"] != "GET, HEAD" {
		t.Fatal(status, headers)
	}
	status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/m%61p"})
	if status != 200 {
		t.Fatal("encoded dataset map path did not use canonical routing", status)
	}
	status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map", RawQuery: "collections=buildings"})
	if status != 400 {
		t.Fatal("collection map accepted dataset selection", status)
	}
	for _, path := range []string{"/ogc/", "/ogc/collections/roads"} {
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path})
		var metadata struct {
			CRS    []string
			Extent *common.Extent
			Links  []common.Link
		}
		if err := json.Unmarshal(data, &metadata); err != nil || status != 200 || len(metadata.CRS) != 1 || metadata.CRS[0] != common.CRS84 {
			t.Fatal(path, string(data), err)
		}
		found := false
		for _, link := range metadata.Links {
			if link.Rel == "http://www.opengis.net/def/rel/ogc/1.0/map" {
				found = true
				if strings.Contains(link.Href, "?") {
					t.Fatal("map discovery must permit Accept negotiation", link)
				}
			}
		}
		if !found || path == "/ogc/" && metadata.Extent == nil {
			t.Fatal(path, metadata)
		}
	}
}

func TestCoverageMetadataResources(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	service := &coverages.Service{Formats: []string{common.JSON}, Reader: coverages.ReaderFunc(func(context.Context, coverages.Request) (response.Payload, error) {
		return response.Bytes(common.JSON, []byte(`{}`)), nil
	}), DomainSet: json.RawMessage(`{"type":"DomainSet","generalGrid":{"axisLabels":["x","y"]}}`), RangeType: json.RawMessage(`{"type":"DataRecord","field":[{"name":"temperature"}]}`)}
	c.Collections[0].Coverage = service
	e := engine(t, c, 1)
	service.DomainSet[0], service.RangeType[0] = 'X', 'X'
	for _, name := range []string{"domainset", "rangetype"} {
		path := "/ogc/collections/roads/coverage/" + name
		status, data, headers := read(t, e, api.Input{Method: "GET", EscapedPath: path})
		if status != 200 || !json.Valid(data) || headers["Content-Type"] != common.JSON || headers["ETag"] == "" {
			t.Fatal(status, string(data), headers)
		}
		for _, input := range []api.Input{{Method: "GET", EscapedPath: path, RawQuery: "subset=x(0)"}, {Method: "GET", EscapedPath: path, Accept: "image/png"}} {
			status, _, _ := read(t, e, input)
			if status != 400 && status != 406 {
				t.Fatal(status)
			}
		}
	}
	_, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads"})
	var metadata common.Collection
	if err := json.Unmarshal(data, &metadata); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"domainset", "rangetype"} {
		found := false
		for _, link := range metadata.Links {
			if link.Rel == "http://www.opengis.net/def/rel/ogc/1.0/coverage-"+name {
				found = link.Href == "https://example.test/ogc/collections/roads/coverage/"+name && link.Type == common.JSON
			}
		}
		if !found {
			t.Fatal("missing usable coverage metadata link", name, metadata.Links)
		}
	}
}

func TestMapCRS84Bounds(t *testing.T) {
	const secure = "https://www.opengis.net/def/crs/OGC/1.3/CRS84"
	const projected = "http://www.opengis.net/def/crs/EPSG/0/3857"
	for _, tc := range []struct {
		name, crs, bbox string
		status          int
	}{
		{"http crossing", common.CRS84, "170,-10,-170,10", 200},
		{"https crossing", secure, "170,-10,-170,10", 200},
		{"http latitude", common.CRS84, "170,-10,175,100", 400},
		{"https latitude", secure, "170,-10,175,100", 400},
		{"projected", projected, "170,-10,175,100", 200},
		{"projected reversed", projected, "170,-10,-170,10", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			calls := 0
			c.Collections[0].Map = &maps.Service{
				Formats: []string{"image/png"}, CRS: []string{common.CRS84, tc.crs}, DefaultCRS: tc.crs,
				Renderer: maps.RendererFunc(func(_ context.Context, r maps.Request) (maps.Result, error) {
					calls++
					return maps.Result{Content: response.Bytes(r.Format, []byte("map")), Width: r.Width, Height: r.Height, BBox: r.BBox, CRS: r.CRS}, nil
				}),
			}
			e := engine(t, c, 1)
			query := "bbox=" + tc.bbox + "&bbox-crs=" + url.QueryEscape(tc.crs)
			in := api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map", RawQuery: query}
			status, _, headers := read(t, e, in)
			if status != tc.status || tc.status == 400 && calls != 0 || tc.status == 200 && calls != 1 {
				t.Fatalf("status=%d calls=%d", status, calls)
			}
			if status == 200 && (headers["Content-Bbox"] != tc.bbox || tc.crs != projected && headers["Content-Crs"] != "") {
				t.Fatal(headers)
			}
			if status == 200 && tc.crs != projected {
				in.RawQuery = "bbox=" + tc.bbox
				status, _, headers = read(t, e, in)
				if status != 200 || headers["Content-Bbox"] != tc.bbox || headers["Content-Crs"] != "" {
					t.Fatal("implicit bbox-crs", status, headers)
				}
			}
		})
	}
}

func TestMapCRSHeaderDefaults(t *testing.T) {
	for _, crs := range []string{common.CRS84, "https://www.opengis.net/def/crs/OGC/1.3/CRS84", "http://www.opengis.net/def/crs/EPSG/0/3857"} {
		c := catalog(&memoryFeatures{}, tileReader("tile"))
		c.Collections[0].Map = &maps.Service{Formats: []string{"image/png"}, CRS: []string{common.CRS84, crs}, DefaultCRS: crs, Renderer: maps.RendererFunc(func(_ context.Context, r maps.Request) (maps.Result, error) {
			return maps.Result{Content: response.Bytes(r.Format, []byte("map")), Width: r.Width, Height: r.Height, BBox: r.BBox, CRS: r.CRS}, nil
		})}
		e := engine(t, c, 1)
		status, _, headers := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/collections/roads/map"})
		want := ""
		if strings.Contains(crs, "3857") {
			want = "<" + crs + ">"
		}
		if status != 200 || headers["Content-Crs"] != want {
			t.Fatal(crs, status, headers)
		}
	}
}
