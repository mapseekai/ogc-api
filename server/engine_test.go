package server_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/adaptertest"
	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
	"github.com/mapseekai/ogc-api/wms"
	"github.com/mapseekai/ogc-api/wmts"
)

func TestRejectedResponseCancellation(t *testing.T) {
	cfg := makeConfig(t)
	cfg.MaxConcurrent = 1
	var stages []string
	cfg.Observer = func(event server.Event) { stages = append(stages, event.Stage) }
	e := engine(t, cfg)
	in := server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery}
	held, err := e.Handle(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.Finish(t, held)
	stages = nil
	for range 2 {
		ctx, cancel := context.WithCancel(t.Context())
		p, err := e.Handle(ctx, in)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		n, err := p.Body.Read(make([]byte, 1))
		_ = p.Finish(int64(n), err)
		if p.Status != 503 || n != 0 || !errors.Is(err, context.Canceled) {
			t.Errorf("status %d read %d err %v", p.Status, n, err)
		}
	}
	if strings.Join(stages, ",") != "reject,reject" {
		t.Fatal(stages)
	}
}

func TestProviderCloseDiagnostic(t *testing.T) {
	for _, version := range []string{"1.0.0", "1.3.0"} {
		t.Run(version, func(t *testing.T) {
			cfg := makeConfig(t)
			cleanup := errors.New("private cleanup")
			public := owscore.Invalid("FORMAT")
			body := &trackedBody{Reader: strings.NewReader("x"), closeErr: cleanup}
			cfg.Handlers.GetMap = func(context.Context, *wms.MapRequest) (response.Payload, error) {
				return response.Stream("image/png", body, 1), public
			}
			query := strings.TrimSuffix(adaptertest.MapQuery(version), "&EXCEPTIONS=WMS_XML")
			p, err := engine(t, cfg).Handle(t.Context(), server.Input{Method: "GET", Protocol: owscore.WMS, RawQuery: query})
			if err != nil {
				t.Fatal(err)
			}
			data := readPlan(t, p)
			if p.Status != 200 || body.closes != 1 || !errors.Is(p.ProtocolError, public) || !errors.Is(p.ProtocolError, cleanup) ||
				bytes.Contains(data, []byte(cleanup.Error())) || (version == "1.0.0") != (len(data) == 0) {
				t.Fatal(p.Status, body.closes, p.ProtocolError, string(data))
			}
		})
	}
}

func TestHandlerOwnsRequestFormat(t *testing.T) {
	mapQuery := adaptertest.MapQuery("1.3.0")
	for _, tc := range []struct {
		name         string
		protocol     owscore.Protocol
		query, media string
	}{
		{"map", owscore.WMS, mapQuery, "image/png"},
		{"map info", owscore.WMS, strings.Replace(mapQuery, "REQUEST=GetMap", "REQUEST=GetFeatureInfo", 1) + "&QUERY_LAYERS=world&INFO_FORMAT=application/json&I=1&J=1", "application/json"},
		{"tile", owscore.WMTS, adaptertest.TileQuery, "image/png"},
		{"tile info", owscore.WMTS, strings.Replace(adaptertest.TileQuery, "REQUEST=GetTile", "REQUEST=GetFeatureInfo", 1) + "&INFOFORMAT=application/json&I=1&J=1", "application/json"},
	} {
		for _, media := range []string{tc.media, "text/plain"} {
			t.Run(tc.name+"/"+media, func(t *testing.T) {
				body := &trackedBody{Reader: strings.NewReader("x")}
				result := func(format *string) (response.Payload, error) {
					if *format != tc.media {
						t.Errorf("negotiated %q, want %q", *format, tc.media)
					}
					*format = "text/plain"
					return response.Stream(media, body, 1), nil
				}
				cfg := makeConfig(t)
				cfg.Handlers.GetMap = func(_ context.Context, r *wms.MapRequest) (response.Payload, error) {
					return result(&r.Format)
				}
				cfg.Handlers.GetWMSFeatureInfo = func(_ context.Context, r *wms.FeatureInfoRequest) (response.Payload, error) {
					return result(&r.InfoFormat)
				}
				cfg.Handlers.GetTile = func(_ context.Context, r *wmts.TileRequest) (response.Payload, error) {
					return result(&r.Format)
				}
				cfg.Handlers.GetWMTSFeatureInfo = func(_ context.Context, r *wmts.FeatureInfoRequest) (response.Payload, error) {
					return result(&r.InfoFormat)
				}
				plan, err := engine(t, cfg).Handle(t.Context(), server.Input{Method: "GET", Protocol: tc.protocol, RawQuery: tc.query})
				if err != nil {
					t.Fatal(err)
				}
				data := readPlan(t, plan)
				if media == tc.media {
					if plan.Status != 200 || plan.ProtocolError != nil || plan.Headers["Content-Type"] != media || string(data) != "x" {
						t.Errorf("expected matching payload, got %d %s", plan.Status, data)
					}
				} else if plan.ProtocolError == nil || string(data) == "x" {
					t.Errorf("accepted a mismatched payload: %d %s", plan.Status, data)
				}
				if body.closes != 1 {
					t.Errorf("closes = %d", body.closes)
				}
			})
		}
	}
}

func TestConditionalResults(t *testing.T) {
	inputs := map[string]server.Input{
		"WMS":       {Method: "GET", Protocol: owscore.WMS, RawQuery: adaptertest.MapQuery("1.3.0")},
		"WMTS KVP":  {Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery},
		"WMTS REST": {Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: "/tiles/world/default/local/10m/2/3.png"},
	}
	for name, input := range inputs {
		for _, tc := range []struct {
			name, condition string
			state           response.State
			allow           bool
			want            int
		}{
			{"unconditional", "", response.Content, false, 200},
			{"miss", `"other"`, response.Content, false, 200},
			{"match", `"v1"`, response.Content, false, 304},
			{"weak", `W/"v1"`, response.Content, false, 304},
			{"wildcard", "*", response.Content, false, 304},
			{"backend not modified", `"v1"`, response.NotModified, false, 304},
			{"empty enabled", "", response.NoContent, true, 204},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				config := makeConfig(t)
				config.MaxConcurrent = 1
				config.AllowNoContent = tc.allow
				var calls, checks int
				body := &trackedBody{Reader: strings.NewReader("data")}
				backend := func(conditions response.Conditions) (response.Payload, error) {
					calls++
					if conditions.IfNoneMatch != tc.condition || conditions.AcceptEncoding != "gzip" {
						t.Fatal(conditions)
					}
					p := response.Payload{State: tc.state}
					if tc.state == response.Content {
						p = response.Stream("image/png", body, 4)
					}
					p.Cache = response.Cache{ETag: `"v1"`, CacheControl: "private", LastModified: time.Unix(100, 0)}
					p.ContentEncoding = "gzip"
					p.Vary = "Authorization, X-API-Key"
					return p, nil
				}
				config.Handlers.GetMap = func(_ context.Context, r *wms.MapRequest) (response.Payload, error) { return backend(r.Conditions) }
				config.Handlers.GetTile = func(_ context.Context, r *wmts.TileRequest) (response.Payload, error) { return backend(r.Conditions) }
				config.BeforeResponse = func(_ context.Context, in server.Input) error {
					if strings.Contains(in.RawQuery, "GetCapabilities") {
						return nil
					}
					checks++
					if body.closes != 0 {
						t.Fatal("closed before host recheck")
					}
					return nil
				}
				input.IfNoneMatch, input.AcceptEncoding = tc.condition, "gzip"
				e := engine(t, config)
				plan, err := e.Handle(context.Background(), input)
				if err != nil {
					t.Fatal(err)
				}
				if plan.Status != tc.want || calls != 1 || checks != 1 {
					t.Fatal(plan.Status, calls, checks)
				}
				if plan.Headers["ETag"] != `"v1"` || plan.Headers["Cache-Control"] != "private" || plan.Headers["Last-Modified"] == "" {
					t.Fatal(plan.Headers)
				}
				if !strings.Contains(plan.Headers["Vary"], "Authorization") || !strings.Contains(plan.Headers["Vary"], "Accept-Encoding") {
					t.Fatal(plan.Headers)
				}
				if tc.want != 200 && plan.Headers["Content-Length"] != "" {
					t.Fatal(plan.Headers)
				}
				if tc.want != 204 && plan.Headers["Content-Encoding"] != "gzip" {
					t.Fatal(plan.Headers)
				}
				if tc.want == 200 && body.closes != 0 {
					t.Fatal("lazy body closed")
				}
				data := readPlan(t, plan)
				if tc.want == 200 && string(data) != "data" || tc.want != 200 && len(data) != 0 {
					t.Fatal(string(data))
				}
				_ = plan.Finish(0, nil)
				if tc.state == response.Content && body.closes != 1 {
					t.Fatal(body.closes)
				}
				// A completed bodyless result must release the same admission slot.
				status, _ := call(t, e, capabilities(owscore.WMTS, "1.0.0"))
				if status != 200 {
					t.Fatal("slot leaked", status)
				}
			})
		}
	}
}

func TestConditionalResultsRejectUnsafeSuccess(t *testing.T) {
	for _, mode := range []string{"empty disabled", "backend failure", "revoked", "stopped", "version changed", "invalid tile", "unsolicited 304"} {
		t.Run(mode, func(t *testing.T) {
			config := makeConfig(t)
			var calls, checks int
			config.AllowNoContent = mode != "empty disabled"
			config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
				calls++
				if mode == "backend failure" {
					return response.Payload{State: response.NoContent}, errors.New("backend broke")
				}
				if mode == "empty disabled" {
					return response.Payload{State: response.NoContent}, nil
				}
				return response.Payload{State: response.NotModified, Cache: response.Cache{ETag: `"v1"`}}, nil
			}
			config.BeforeResponse = func(context.Context, server.Input) error {
				checks++
				if mode == "revoked" || mode == "stopped" || mode == "version changed" {
					return owscore.Fail(owscore.Unavailable, "", "Resource changed")
				}
				return nil
			}
			input := server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery, IfNoneMatch: `"v1"`}
			if mode == "invalid tile" {
				input.RawQuery = strings.Replace(input.RawQuery, "TILEROW=0", "TILEROW=999999", 1)
			}
			if mode == "unsolicited 304" {
				input.IfNoneMatch = ""
			}
			plan, err := engine(t, config).Handle(context.Background(), input)
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.Finish(t, plan)
			if plan.Status == 204 || plan.Status == 304 || plan.ProtocolError == nil {
				t.Fatal(plan.Status, plan.ProtocolError)
			}
			if mode == "invalid tile" && (calls != 0 || checks != 0) {
				t.Fatal("validation bypass", calls, checks)
			}
			if mode == "backend failure" && checks != 0 {
				t.Fatal("checked failed backend")
			}
		})
	}
}

func TestConditionalHeaderBudgetAndEmptyInfoPolicy(t *testing.T) {
	config := makeConfig(t)
	config.MaxHeaderBytes = 4
	var calls int
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		calls++
		return response.Bytes("image/png", nil), nil
	}
	status, _ := call(t, engine(t, config), server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery, AcceptEncoding: "gzip", IfNoneMatch: "*"})
	if status == 200 || calls != 0 {
		t.Fatal(status, calls)
	}
	config = makeConfig(t)
	config.AllowNoContent = true
	config.Handlers.GetWMTSFeatureInfo = func(context.Context, *wmts.FeatureInfoRequest) (response.Payload, error) {
		return response.Payload{State: response.NoContent}, nil
	}
	query := strings.Replace(adaptertest.TileQuery, "REQUEST=GetTile", "REQUEST=GetFeatureInfo", 1) + "&I=0&J=0&INFOFORMAT=application/json"
	plan, err := engine(t, config).Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: query})
	if err != nil {
		t.Fatal(err)
	}
	defer testutil.Finish(t, plan)
	if plan.Status == 204 || plan.ProtocolError == nil {
		t.Fatal("empty policy escaped tile/map profile", plan.Status)
	}
}

func TestBeforeResponsePanicReleasesContent(t *testing.T) {
	config := makeConfig(t)
	config.MaxConcurrent = 1
	body := &trackedBody{Reader: strings.NewReader("tile")}
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		return response.Stream("image/png", body, 4), nil
	}
	config.BeforeResponse = func(_ context.Context, input server.Input) error {
		if input.IfNoneMatch != "" {
			panic("host state failure")
		}
		return nil
	}
	e := engine(t, config)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("host panic swallowed")
			}
		}()
		_, _ = e.Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery, IfNoneMatch: "*"})
	}()
	if body.closes != 1 {
		t.Fatal(body.closes)
	}
	status, _ := call(t, e, capabilities(owscore.WMTS, "1.0.0"))
	if status != 200 {
		t.Fatal("slot leaked", status)
	}
}

func TestConditionalDiscardCancellationIsNotSuccess(t *testing.T) {
	config := makeConfig(t)
	config.MaxConcurrent = 1
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := &cancelCloseBody{cancel: cancel}
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		p := response.Payload{ContentType: "image/png", Body: body, Length: 4}
		p.Cache.ETag = `"v1"`
		return p, nil
	}
	e := engine(t, config)
	plan, err := e.Handle(parent, server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery, IfNoneMatch: `"v1"`})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status == 304 || plan.ProtocolError == nil {
		t.Fatal("canceled discard became a successful response", plan.Status)
	}
	_ = plan.Finish(0, nil)
	_ = plan.Finish(0, nil)
	if body.reads != 0 || body.closes != 1 {
		t.Fatal(body.reads, body.closes)
	}
	status, _ := call(t, e, capabilities(owscore.WMTS, "1.0.0"))
	if status != 200 {
		t.Fatal("slot leaked", status)
	}
}

func TestConditionalDiscardPanicReleasesAdmission(t *testing.T) {
	for _, tc := range []struct {
		name     string
		stream   bool
		closeErr error
	}{
		{"stream", true, nil},
		{"body", false, nil},
		{"body close failure", false, errors.New("discard failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkConditionalDiscardPanic(t, tc.stream, tc.closeErr)
		})
	}
}

func TestAdmissionHeldUntilFinish(t *testing.T) {
	config := makeConfig(t)
	var stages []string
	config.Observer = func(event server.Event) { stages = append(stages, event.Stage) }
	config.MaxConcurrent = 1
	e := engine(t, config)
	input := server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery}
	first, err := e.Handle(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.Handle(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != 503 || second.Headers["Retry-After"] != "1" {
		t.Fatal(second.Status, second.Headers)
	}
	readPlan(t, second)
	if strings.Join(stages, ",") != "start,business,handoff,reject" {
		t.Fatal(stages)
	}
	if err := first.Finish(0, nil); err != nil {
		t.Fatal(err)
	}
	if err := first.Finish(0, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(stages, ",") != "start,business,handoff,reject,finish" {
		t.Fatal(stages)
	}
	status, _ := call(t, e, input)
	if status != 200 {
		t.Fatal("admission slot not released")
	}
}

// WMTS 07-057r7 Table 26 distinguishes pixels outside a tile from an
// unavailable tile. ETS 1.11 conflates the two in its KVP assertions.
func TestWMTSFeatureInfoPixelBounds(t *testing.T) {
	e := engine(t, makeConfig(t))
	query := strings.Replace(adaptertest.TileQuery, "REQUEST=GetTile", "REQUEST=GetFeatureInfo", 1) + "&INFOFORMAT=application/json"
	for _, tc := range []struct {
		pixels, locator string
	}{
		{"I=255&J=255", ""},
		{"I=256&J=255", "I"},
		{"I=255&J=256", "J"},
	} {
		t.Run(tc.pixels, func(t *testing.T) {
			status, body := call(t, e, server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: query + "&" + tc.pixels})
			if tc.locator == "" {
				if status != 200 {
					t.Fatalf("last pixel: %d %s", status, body)
				}
				return
			}
			var report struct {
				Exception struct {
					Code    string `xml:"exceptionCode,attr"`
					Locator string `xml:"locator,attr"`
				}
			}
			if err := xml.Unmarshal(body, &report); err != nil {
				t.Fatal(err)
			}
			if status != 400 || report.Exception.Code != "PointIJOutOfRange" || report.Exception.Locator != tc.locator {
				t.Fatalf("expected 400 PointIJOutOfRange for %s, got %d %s", tc.locator, status, body)
			}
		})
	}
}

func TestCiteProtocolExceptionsAndNegotiation(t *testing.T) {
	e := engine(t, makeConfig(t))
	for _, tc := range []struct {
		name     string
		input    server.Input
		status   int
		contains string
	}{
		{"WMS capabilities ignores unsupported format", server.Input{Method: "GET", Protocol: owscore.WMS, RawQuery: "SERVICE=WMS&VERSION=1.3.0&REQUEST=GetCapabilities&FORMAT=invalid"}, 200, "WMS_Capabilities"},
		{"WMS unknown query layer", server.Input{Method: "GET", Protocol: owscore.WMS, RawQuery: "SERVICE=WMS&VERSION=1.3.0&REQUEST=GetFeatureInfo&LAYERS=world&STYLES=&CRS=CRS:84&BBOX=-180,-90,180,90&WIDTH=256&HEIGHT=256&FORMAT=image/png&QUERY_LAYERS=unknown&I=0&J=0&INFO_FORMAT=application/json"}, 200, `code="LayerNotDefined"`},
		{"WMTS unknown operation", server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: "SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetBOGUS"}, 400, `exceptionCode="InvalidParameterValue"`},
		{"WMTS missing tile format", server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: strings.ReplaceAll(strings.ReplaceAll(adaptertest.TileQuery, "REQUEST=GetTile", "REQUEST=GetFeatureInfo"), "FORMAT=image/png&", "") + "&I=0&J=0&INFOFORMAT=application/json"}, 400, `locator="FORMAT"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, data := call(t, e, tc.input)
			if status != tc.status || !strings.Contains(string(data), tc.contains) {
				t.Fatalf("status %d: %s", status, data)
			}
		})
	}
	for _, tc := range []struct {
		accept string
		status int
	}{{"", 200}, {"image/*", 200}, {"image/png;q=0,*/*;q=1", 406}, {"text/plain", 406}} {
		t.Run("Accept "+tc.accept, func(t *testing.T) {
			plan, err := e.Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: "/tiles/world/default/local/10m/2/3.png", Accept: tc.accept})
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.Finish(t, plan)
			if plan.Status != tc.status {
				t.Fatalf("status %d: %s", plan.Status, readPlan(t, plan))
			}
		})
	}
	config := makeConfig(t)
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		return response.Bytes("image/png;profile=survey", []byte("tile")), nil
	}
	qualified := engine(t, config)
	status, _ := call(t, qualified, server.Input{Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: "/tiles/world/default/local/10m/2/3.png", Accept: "image/png;profile=survey"})
	if status != 200 {
		t.Fatalf("actual representation parameters were ignored: %d", status)
	}
}

func TestClosePanicReleasesAdmission(t *testing.T) {
	config := makeConfig(t)
	config.MaxConcurrent = 1
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		return response.Stream("image/png", &panicCloseBody{Reader: strings.NewReader("tile")}, 4), nil
	}
	e := engine(t, config)
	plan, err := e.Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("close panic was swallowed")
			}
		}()
		_ = plan.Finish(0, nil)
	}()
	next, err := e.Handle(context.Background(), capabilities(owscore.WMTS, "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != 200 {
		t.Fatal("close panic leaked admission slot")
	}
	readPlan(t, next)
}

func TestCapabilitiesAndExceptionsGolden(t *testing.T) {
	e := engine(t, makeConfig(t))
	for _, version := range wms.Versions() {
		t.Run(version, func(t *testing.T) {
			status, data := call(t, e, capabilities(owscore.WMS, version))
			if status != 200 {
				t.Fatalf("capabilities %s: %s", version, data)
			}
			golden(t, "wms_"+version+"_capabilities.xml", data)
			plan, err := exception.Encode(owscore.Meta{Protocol: owscore.WMS, Version: version, Binding: owscore.KVP}, owscore.Fail(owscore.InvalidCRS, "CRS", "Unknown CRS < & >"))
			if err != nil {
				t.Fatal(err)
			}
			golden(t, "wms_"+version+"_exception.xml", readPlan(t, plan))

		})
	}
	status, data := call(t, e, capabilities(owscore.WMTS, "1.0.0"))
	if status != 200 {
		t.Fatal(status, string(data))
	}
	golden(t, "wmts_1.0.0_capabilities.xml", data)
	plan, err := exception.Encode(owscore.Meta{Protocol: owscore.WMTS, Version: "1.0.0", Binding: owscore.KVP}, owscore.Fail(owscore.TileOutOfRange, "TILECOL", "Tile is outside the declared matrix"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "wmts_1.0.0_exception.xml", readPlan(t, plan))
}

func TestOptionalOperationsNotAdvertised(t *testing.T) {
	config := makeConfig(t)
	config.Handlers.GetWMSFeatureInfo = nil
	config.Handlers.GetWMTSFeatureInfo = nil
	e := engine(t, config)
	for _, protocol := range []owscore.Protocol{owscore.WMS, owscore.WMTS} {
		t.Run(string(protocol), func(t *testing.T) {
			version := "1.3.0"
			if protocol == owscore.WMTS {
				version = "1.0.0"
			}
			_, data := call(t, e, capabilities(protocol, version))
			if bytes.Contains(data, []byte("GetFeatureInfo")) || bytes.Contains(data, []byte("InfoFormat")) || bytes.Contains(data, []byte(`queryable="1"`)) || bytes.Contains(data, []byte(`resourceType="FeatureInfo"`)) {
				t.Fatal("unregistered operation was advertised", string(data))
			}

		})
	}
}

func TestUpdateSequenceAndSections(t *testing.T) {
	maps, tiles := demo.Catalogs()
	maps.UpdateSequence = "release-b"
	tiles.UpdateSequence = "release-b"
	s, err := server.NewSnapshot(&maps, &tiles)
	if err != nil {
		t.Fatal(err)
	}
	config := makeConfig(t)
	config.Catalog = server.Static(s)
	config.CompareUpdateSequence = func(a, b string) (int, error) { return strings.Compare(a, b), nil }
	e := engine(t, config)
	for _, tc := range []struct {
		protocol                    owscore.Protocol
		version, sequence, expected string
	}{
		{owscore.WMS, "1.3.0", "release-b", "CurrentUpdateSequence"},
		{owscore.WMS, "1.3.0", "release-c", "InvalidUpdateSequence"},
		{owscore.WMS, "1.3.0", "release-a", "WMS_Capabilities"},
		{owscore.WMTS, "1.0.0", "release-c", "InvalidUpdateSequence"},
	} {
		t.Run(fmt.Sprintf("%s_%s", tc.protocol, tc.sequence), func(t *testing.T) {
			input := capabilities(tc.protocol, tc.version)
			input.RawQuery += "&UPDATESEQUENCE=" + tc.sequence
			_, data := call(t, e, input)
			if !bytes.Contains(data, []byte(tc.expected)) {
				t.Fatal(string(data))
			}

		})
	}
	input := capabilities(owscore.WMTS, "1.0.0")
	input.RawQuery += "&UPDATESEQUENCE=release-b"
	_, data := call(t, e, input)
	if !bytes.Contains(data, []byte("Capabilities")) || bytes.Contains(data, []byte("Contents")) {
		t.Fatal(string(data))
	}
	input = capabilities(owscore.WMTS, "1.0.0")
	input.RawQuery += "&SECTIONS=Contents"
	_, data = call(t, e, input)
	if !bytes.Contains(data, []byte("Contents")) || bytes.Contains(data, []byte("ServiceIdentification")) {
		t.Fatal(string(data))
	}
}

func TestProviderReceivesNormalizedModel(t *testing.T) {
	config := makeConfig(t)
	config.Handlers.GetMap = func(_ context.Context, r *wms.MapRequest) (response.Payload, error) {
		if r.Bounds != [4]float64{100, 20, 110, 30} || !r.Normalized {
			t.Errorf("incorrect normalized model: %+v", r)
		}
		return demo.PNG(), nil
	}
	config.Handlers.GetTile = func(_ context.Context, r *wmts.TileRequest) (response.Payload, error) {
		if r.TileMatrix != "L00" || r.TileMatrixSet != "local" {
			t.Error("matrix identifier was converted to zoom")
		}
		return demo.PNG(), nil
	}
	e := engine(t, config)
	for _, version := range wms.Versions() {
		t.Run(version, func(t *testing.T) {
			call(t, e, server.Input{Method: "GET", Protocol: owscore.WMS, RawQuery: adaptertest.MapQuery(version)})

		})
	}
	call(t, e, server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery})
	call(t, e, server.Input{Method: "GET", Protocol: owscore.WMTS, Binding: owscore.REST, EscapedPath: "/tiles/world/default/local/L00/0/0.png"})
}

func TestWMSHTTP200ErrorRemainsObservable(t *testing.T) {
	config := makeConfig(t)
	var observed error
	config.Observer = func(event server.Event) {
		if event.Stage == "finish" {
			observed = event.ProtocolError
		}
	}
	status, _ := call(t, engine(t, config), server.Input{
		Method: "GET", Protocol: owscore.WMS,
		RawQuery: strings.ReplaceAll(adaptertest.MapQuery("1.3.0"), "LAYERS=world", "LAYERS=missing"),
	})
	var protocolError *owscore.Error
	if status != 200 || !errors.As(observed, &protocolError) || protocolError.Kind != owscore.LayerNotDefined {
		t.Fatalf("lost protocol error: status %d, error %v", status, observed)
	}
}

func TestDimensionCapabilitiesGolden(t *testing.T) {
	maps, tiles := demo.Catalogs()
	mapLayer := maps.Layers["world"]
	mapLayer.Dimensions = map[string]owscore.Dimension{"time": {
		Units: "ISO8601", Default: "2026-01-01", Values: []string{"2026-01-01", "2026-01-02"}, Current: true, MultipleValues: true,
	}}
	maps.Layers["world"] = mapLayer
	tileLayer := tiles.Layers["world"]
	tileLayer.Dimensions = map[string]owscore.Dimension{"Time": {
		Units: "ISO8601", UnitSymbol: "date", Default: "2026-01-01", Values: []string{"2026-01-01", "2026-01-02"}, Current: true,
	}}
	tiles.Layers["world"] = tileLayer
	snapshot, err := server.NewSnapshot(&maps, &tiles)
	if err != nil {
		t.Fatal(err)
	}
	config := makeConfig(t)
	config.Catalog = server.Static(snapshot)
	config.WMS.Versions = []string{"1.1.0", "1.1.1", "1.3.0"}
	e := engine(t, config)
	for _, version := range config.WMS.Versions {
		t.Run(version, func(t *testing.T) {
			status, data := call(t, e, capabilities(owscore.WMS, version))
			if status != 200 {
				t.Fatal(status, string(data))
			}
			golden(t, "wms_"+version+"_dimensions.xml", data)

		})
	}
	status, data := call(t, e, capabilities(owscore.WMTS, "1.0.0"))
	if status != 200 {
		t.Fatal(status, string(data))
	}
	golden(t, "wmts_1.0.0_dimensions.xml", data)
}

func TestErrorResponseHonorsParentCancellation(t *testing.T) {
	config := makeConfig(t)
	config.Timeout = time.Millisecond
	body := &trackedBody{Reader: strings.NewReader("discarded")}
	config.Handlers.GetTile = func(ctx context.Context, _ *wmts.TileRequest) (response.Payload, error) {
		<-ctx.Done()
		return response.Stream("image/png", body, -1), ctx.Err()
	}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	plan, err := engine(t, config).Handle(parent, server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	data, readErr := io.ReadAll(plan.Body)
	finishErr := plan.Finish(int64(len(data)), readErr)
	if len(data) != 0 || !errors.Is(readErr, context.Canceled) || !errors.Is(finishErr, context.Canceled) || body.closes != 1 {
		t.Fatalf("parent cancellation ignored: bytes=%d read=%v finish=%v closes=%d", len(data), readErr, finishErr, body.closes)
	}
}

func TestObserverDispatchStages(t *testing.T) {
	cfg := makeConfig(t)
	cfg.MaxConcurrent = 1
	var stages []string
	cfg.Observer = func(event server.Event) { stages = append(stages, event.Stage) }
	e := engine(t, cfg)
	in := server.Input{Method: "POST", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery}
	if status, _ := call(t, e, in); status != 405 || strings.Join(stages, ",") != "start,handoff,finish" {
		t.Fatal(status, stages)
	}
	stages = nil
	in.Method = "GET"
	plan, err := e.Handle(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	admitted := stages
	stages = nil
	status, _ := call(t, e, in)
	rejected := stages
	stages = admitted
	readPlan(t, plan)
	if status != 503 || strings.Join(rejected, ",") != "reject" {
		t.Fatal(status, rejected)
	}
	if plan.Status != 200 || strings.Join(stages, ",") != "start,business,handoff,finish" {
		t.Fatal(plan.Status, stages)
	}
}

func TestFinishObserverPanicStillCancelsAndCloses(t *testing.T) {
	config := makeConfig(t)
	body := &trackedBody{Reader: strings.NewReader("tile")}
	var callbackCtx context.Context
	panicValue := errors.New("finish observer panic")
	config.Handlers.GetTile = func(ctx context.Context, _ *wmts.TileRequest) (response.Payload, error) {
		callbackCtx = ctx
		return response.Stream("image/png", body, 4), nil
	}
	config.Observer = func(e server.Event) {
		if e.Stage == "finish" {
			panic(panicValue)
		}
	}
	plan, err := engine(t, config).Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if got := recover(); got != panicValue {
				t.Errorf("panic changed: %v", got)
			}
		}()
		_ = plan.Finish(0, nil)
	}()
	if body.closes != 1 || !errors.Is(callbackCtx.Err(), context.Canceled) {
		t.Fatalf("closes=%d context=%v", body.closes, callbackCtx.Err())
	}
	if err := plan.Finish(0, nil); err != nil {
		t.Fatal(err)
	}
	if body.closes != 1 {
		t.Fatal("duplicate close")
	}
}

func TestStartObserverPanicDoesNotInvokeProvider(t *testing.T) {
	config := makeConfig(t)
	called := false
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		called = true
		return response.Payload{}, nil
	}
	panicValue := errors.New("start observer panic")
	config.Observer = func(e server.Event) {
		if e.Stage == "start" {
			panic(panicValue)
		}
	}
	e := engine(t, config)
	defer func() {
		if got := recover(); got != panicValue {
			t.Errorf("panic changed: %v", got)
		}
		if called {
			t.Error("provider invoked after start panic")
		}
	}()
	_, _ = e.Handle(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery})
}

func TestErrorDocumentHasBoundedIndependentContext(t *testing.T) {
	snapshot, err := server.NewSnapshot(nil, &wmts.Catalog{Service: owscore.Service{Title: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := server.New(server.Config{
		Catalog: server.Static(snapshot), WMTSURL: "https://example.test/wmts", Timeout: time.Nanosecond,
		Handlers: server.Handlers{GetTile: func(context.Context, *wmts.TileRequest) (response.Payload, error) {
			t.Fatal("invalid request reached provider")
			return response.Payload{}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"finish", "parent cancellation", "send deadline"} {
		t.Run(scenario, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			plan, err := e.Handle(parent, server.Input{Method: "GET", Protocol: owscore.WMTS})
			if err != nil {
				t.Fatal(err)
			}
			defer testutil.Finish(t, plan)
			if plan.ProtocolError == nil {
				t.Fatal("expected an error response")
			}
			// Exercise the public Reader contract rather than asserting its private wrapper type.
			prefix := make([]byte, 1)
			if n, err := plan.Body.Read(prefix); n != 1 || err != nil {
				t.Fatalf("error response lost its independent send window: n=%d error=%v", n, err)
			}
			want := context.Canceled
			switch scenario {
			case "finish":
				if err := plan.Finish(0, nil); err != nil {
					t.Fatal(err)
				}
			case "parent cancellation":
				cancel()
			case "send deadline":
				// Allow the context timer goroutine to run after its one-second deadline.
				timer := time.NewTimer(time.Second + 50*time.Millisecond)
				defer timer.Stop()
				<-timer.C
				want = context.DeadlineExceeded
			}
			if _, err := plan.Body.Read(prefix); !errors.Is(err, want) {
				t.Fatalf("%s: read returned %v, want %v", scenario, err, want)
			}
		})
	}
}

func TestTimeoutExceptionRemainsReadable(t *testing.T) {
	config := makeConfig(t)
	config.Timeout = time.Millisecond
	config.Handlers.GetTile = func(ctx context.Context, _ *wmts.TileRequest) (response.Payload, error) {
		<-ctx.Done()
		return response.Payload{}, ctx.Err()
	}
	plan, err := engine(t, config).Handle(context.Background(), server.Input{
		Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery,
	})
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(plan.Body)
	_ = plan.Finish(int64(len(data)), readErr)
	if readErr != nil || !bytes.Contains(data, []byte("ExceptionReport")) {
		t.Fatalf("generated error plan cannot be sent: status=%d declared-length=%d bytes=%d read-error=%v", plan.Status, plan.Length, len(data), readErr)
	}
}

func TestObserverPanicReleasesTransferredBody(t *testing.T) {
	for _, stage := range []string{"business", "handoff"} {
		t.Run(stage, func(t *testing.T) {
			config := makeConfig(t)
			parent := t.Context()
			body := &trackedBody{Reader: strings.NewReader("tile")}
			var callbackCtx context.Context
			config.Handlers.GetTile = func(ctx context.Context, _ *wmts.TileRequest) (response.Payload, error) {
				callbackCtx = ctx
				return response.Stream("image/png", body, 4), nil
			}
			config.Observer = func(event server.Event) {
				if event.Stage == stage {
					panic("observer fixture panic")
				}
			}
			e := engine(t, config)
			var recovered any
			func() {
				defer func() { recovered = recover() }()
				plan, err := e.Handle(parent, server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery})
				if plan != nil {
					_ = plan.Finish(0, err)
				}
			}()
			if recovered == nil {
				t.Fatal("expected observer panic to reach the host")
			}
			closed := body.closes
			ctxErr := callbackCtx.Err()
			if body.closes == 0 {
				_ = body.Close()
			}
			if closed != 1 || ctxErr == nil {
				t.Fatalf("resource ownership lost after %s observer panic: closes=%d context-error=%v", stage, closed, ctxErr)
			}
		})
	}
}

func TestManagedWMSRequiresAdvertisedMap(t *testing.T) {
	opts := server.Options{WMSParsing: wms.ParsePolicy{AllowedOperations: []owscore.Operation{owscore.GetCapabilities}}}
	if _, err := server.NewWithOptions(makeConfig(t), opts); err == nil {
		t.Fatal("managed capabilities would advertise a disabled GetMap")
	}
	opts.WMSParsing.AllowedOperations = []owscore.Operation{owscore.GetMap}
	if _, err := server.NewWithOptions(makeConfig(t), opts); err != nil {
		t.Fatal(err)
	}
}

func TestManagedCompatibilityOptions(t *testing.T) {
	mapCatalog, tileCatalog := demo.Catalogs()
	metadata := wmts.CapabilitiesMetadata{
		WGS84Bounds: map[string][4]float64{"world": {-121, -30, 165, 88}},
		MatrixOrder: map[string][]string{"local": {"L00", "10m"}},
	}
	snapshot, err := server.NewSnapshotWithWMTSMetadata(&mapCatalog, &tileCatalog, metadata)
	if err != nil {
		t.Fatal(err)
	}
	metadata.WGS84Bounds["world"] = [4]float64{}
	metadata.MatrixOrder["local"][0] = "not-a-matrix"

	config := makeConfig(t)
	config.Catalog = server.Static(snapshot)
	config.Limits.MaxParameters = 12
	opts := server.Options{
		WMSParsing: wms.ParsePolicy{
			AllowedOperations: []owscore.Operation{owscore.GetCapabilities, owscore.GetMap},
			IgnoreServiceCase: true,
		},
		WMTSParsing: wmts.ParsePolicy{AcceptApplicationXML: true, FoldKeywords: true},
		WMSCapabilities: wms.CapabilitiesMetadata{
			NamedRootLayer: true,
			OperationEndpoints: map[owscore.Operation]string{
				owscore.GetMap: "https://public.example.test/map?edition=1&preview=2",
			},
		},
		Exceptions: map[owscore.Protocol]exception.Policy{
			owscore.WMTS: {
				Version: "1.0.0",
				Customize: func(_ owscore.Meta, _ owscore.Kind, details exception.Details) exception.Details {
					details.ContentType = "application/xml"
					details.IncludeLocator = true
					return details
				},
			},
		},
	}
	e, err := server.NewWithOptions(config, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.WMSParsing.AllowedOperations[0] = owscore.GetFeatureInfo
	opts.WMSCapabilities.OperationEndpoints[owscore.GetMap] = "https://public.example.test/new"
	delete(opts.Exceptions, owscore.WMTS)

	params, err := kvp.FromValues(url.Values{"service": {"wms"}, "request": {"GetCapabilities"}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := e.HandleParams(context.Background(), server.Input{Method: "GET"}, params)
	if err != nil {
		t.Fatal(err)
	}
	data := readPlan(t, plan)
	var wmsDoc struct {
		Layer struct {
			Name      string `xml:"Name"`
			Queryable string `xml:"queryable,attr"`
		} `xml:"Capability>Layer"`
		Info *struct{} `xml:"Capability>Request>GetFeatureInfo"`
	}
	if err := xml.Unmarshal(data, &wmsDoc); err != nil {
		t.Fatal(err)
	}
	if plan.Status != 200 || wmsDoc.Layer.Name != "world" || wmsDoc.Layer.Queryable != "0" || wmsDoc.Info != nil ||
		!bytes.Contains(data, []byte("/map?edition=1&amp;preview=2&amp;")) {
		t.Fatalf("WMS publication %d: %s", plan.Status, data)
	}

	plan, err = e.Handle(context.Background(), server.Input{
		Method: "GET", RawQuery: "SERVICE=wmts&REQUEST=GETCAPABILITIES&ACCEPTFORMATS=application/xml",
	})
	if err != nil {
		t.Fatal(err)
	}
	data = readPlan(t, plan)
	first := bytes.Index(data, []byte("<ows:Identifier>L00</ows:Identifier>"))
	second := bytes.Index(data, []byte("<ows:Identifier>10m</ows:Identifier>"))
	if !bytes.Contains(data, []byte("<ows:LowerCorner>-121 -30</ows:LowerCorner>")) || first < 0 || second <= first ||
		plan.Status != 200 || plan.Headers["Content-Type"] != "application/xml" {
		t.Fatalf("WMTS publication %d: %s", plan.Status, data)
	}
	plan, err = e.Handle(context.Background(), server.Input{
		Method: "GET", RawQuery: "SERVICE=WMTS&REQUEST=GetCapabilities&ACCEPTVERSIONS=0.0.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	data = readPlan(t, plan)
	if plan.Status != 400 || plan.Headers["Content-Type"] != "application/xml" ||
		!bytes.Contains(data, []byte(`version="1.0.0">`)) || !bytes.Contains(data, []byte(`locator="ACCEPTVERSIONS"`)) {
		t.Fatalf("WMTS exception %d: %s", plan.Status, data)
	}

	params, err = kvp.FromValues(url.Values{"extra": make([]string, 13)}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err = e.HandleParams(context.Background(), server.Input{Method: "GET", Protocol: owscore.WMTS}, params)
	if err != nil {
		t.Fatal(err)
	}
	readPlan(t, plan)
	if plan.Status != 414 || owscore.PublicError(plan.ProtocolError).Kind != owscore.TooLarge {
		t.Fatalf("decoded query exceeded the engine limit: %d %v", plan.Status, plan.ProtocolError)
	}
}

func BenchmarkEngineGetTile(b *testing.B) {
	config, err := demo.Config("https://example.test")
	if err != nil {
		b.Fatal(err)
	}
	e, err := server.New(config)
	if err != nil {
		b.Fatal(err)
	}
	input := server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery}
	b.ReportAllocs()
	for b.Loop() {
		p, err := e.Handle(context.Background(), input)
		if err != nil {
			b.Fatal(err)
		}
		n, err := io.Copy(io.Discard, p.Body)
		if err := p.Finish(n, err); err != nil {
			b.Fatal(err)
		}
		if p.Status != 200 || p.ProtocolError != nil {
			b.Fatalf("status %d, protocol error %v", p.Status, p.ProtocolError)
		}
	}
}

type panicCloseBody struct{ io.Reader }

func (b *panicCloseBody) Close() error { panic("foreign close panic") }

func checkConditionalDiscardPanic(t *testing.T, stream bool, closeErr error) {
	t.Helper()
	cfg := makeConfig(t)
	cfg.MaxConcurrent = 1
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	body := &cancelCloseBody{cancel: cancel, closeErr: closeErr}
	cfg.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		p := response.Payload{ContentType: "image/png", Body: body, Length: 4}
		if stream {
			p = response.Stream("image/png", body, 4)
		}
		p.Cache.ETag = `"v1"`
		return p, nil
	}
	var handoffs int
	cfg.Observer = func(event server.Event) {
		if event.Stage == "handoff" {
			handoffs++
		}
	}
	policy := exception.Policy{Customize: func(_ owscore.Meta, kind owscore.Kind, d exception.Details) exception.Details {
		if kind == owscore.Internal {
			panic("exception callback")
		}
		return d
	}}
	e, err := server.NewWithOptions(cfg, server.Options{Exceptions: map[owscore.Protocol]exception.Policy{owscore.WMTS: policy}})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if got := recover(); got != "exception callback" {
				t.Errorf("panic = %v", got)
			}
		}()
		plan, err := e.Handle(parent, server.Input{Method: "GET", Protocol: owscore.WMTS, RawQuery: adaptertest.TileQuery, IfNoneMatch: `"v1"`})
		if plan != nil {
			_ = plan.Finish(0, err)
		}
	}()
	if handoffs != 0 || body.reads != 0 || body.closes != 1 {
		t.Errorf("handoffs=%d reads=%d closes=%d", handoffs, body.reads, body.closes)
	}
	if status, _ := call(t, e, capabilities(owscore.WMTS, "1.0.0")); status != 200 {
		t.Fatalf("next request status = %d", status)
	}
}

func engine(t *testing.T, config server.Config) *server.Engine {
	t.Helper()
	e, err := server.New(config)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func readPlan(t *testing.T, plan *response.Plan) []byte {
	t.Helper()
	data, err := io.ReadAll(plan.Body)
	finishErr := plan.Finish(int64(len(data)), err)
	if finishErr != nil {
		t.Fatal(finishErr)
	}
	return data
}

func call(t *testing.T, e *server.Engine, input server.Input) (int, []byte) {
	t.Helper()
	plan, err := e.Handle(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	return plan.Status, readPlan(t, plan)
}

func capabilities(protocol owscore.Protocol, version string) server.Input {
	return server.Input{Method: "GET", Protocol: protocol, RawQuery: "SERVICE=" + string(protocol) + "&REQUEST=GetCapabilities&VERSION=" + version}
}

func golden(t *testing.T, name string, data []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	expected, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, expected) {
		t.Fatalf("golden mismatch: %s; regenerate only after reviewing the protocol change", path)
	}
}

type trackedBody struct {
	io.Reader
	closes   int
	closeErr error
}

func (b *trackedBody) Close() error { b.closes++; return b.closeErr }

type cancelCloseBody struct {
	cancel        context.CancelFunc
	reads, closes int
	closeErr      error
}

func (b *cancelCloseBody) Read([]byte) (int, error) { b.reads++; return 0, io.EOF }

func (b *cancelCloseBody) Close() error { b.closes++; b.cancel(); return b.closeErr }
