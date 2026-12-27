package nethttp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mapseekai/ogc-api/adaptertest"
	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/examples/internal/nethttp"
	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
	"github.com/mapseekai/ogc-api/wmts"
)

func TestFinishCountsReadsOnWriteFailure(t *testing.T) {
	for _, mode := range []string{"short", "panic"} {
		t.Run(mode, func(t *testing.T) {
			cfg, err := demo.Config("https://example.test")
			if err != nil {
				t.Fatal(err)
			}
			cfg.MaxConcurrent = 1
			cfg.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
				return response.Bytes("image/png", []byte("tile")), nil
			}
			var finish []server.Event
			cfg.Observer = func(e server.Event) {
				if e.Stage == "finish" {
					finish = append(finish, e)
				}
			}
			engine, err := server.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				got := recover()
				if mode == "short" && got != http.ErrAbortHandler || mode == "panic" && got != "write" {
					t.Errorf("unexpected panic %v", got)
				}
				if len(finish) != 1 || finish[0].BytesRead != 4 || finish[0].Error == nil || mode == "short" && !errors.Is(finish[0].Error, io.ErrClosedPipe) {
					t.Errorf("finish %+v", finish)
				}
				rec := httptest.NewRecorder()
				nethttp.Handler(engine, server.Endpoint{Protocol: owscore.WMTS})(rec, httptest.NewRequest("GET", "/wmts?"+adaptertest.TileQuery, nil))
				if rec.Code != 200 || rec.Body.String() != "tile" || len(finish) != 2 {
					t.Errorf("next request %d %s, finish %+v", rec.Code, rec.Body, finish)
				}
			}()
			nethttp.Handler(engine, server.Endpoint{Protocol: owscore.WMTS})(brokenWriter{httptest.NewRecorder(), mode}, httptest.NewRequest("GET", "/wmts?"+adaptertest.TileQuery, nil))
		})
	}
}

func TestContracts(t *testing.T) { adaptertest.Run(t, start) }

func TestPanickingReaderStillCloses(t *testing.T) {
	config, err := demo.Config("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	body := &panicBody{}
	config.Handlers.GetTile = func(context.Context, *wmts.TileRequest) (response.Payload, error) {
		return response.Stream("image/png", body, -1), nil
	}
	engine, err := server.New(config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("host did not receive the Reader panic")
		}
		if body.closed != 1 {
			t.Errorf("body closed %d times", body.closed)
		}
	}()
	nethttp.Handler(engine, server.Endpoint{Protocol: owscore.WMTS})(
		httptest.NewRecorder(), httptest.NewRequest("GET", "/wmts?"+adaptertest.TileQuery, nil))
}

func TestAPIContracts(t *testing.T) {
	adaptertest.RunAPI(t, func(t *testing.T, engine *api.Engine) string {
		host := httptest.NewServer(nethttp.APIHandler(engine, "public"))
		t.Cleanup(host.Close)
		return host.URL
	})
}

func TestBusinessTimeoutReturnsXMLOverTCP(t *testing.T) {
	config, err := demo.Config("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	config.Timeout = 5 * time.Millisecond
	config.Handlers.GetTile = func(ctx context.Context, _ *wmts.TileRequest) (response.Payload, error) {
		<-ctx.Done()
		return response.Payload{}, ctx.Err()
	}
	e, err := server.New(config)
	if err != nil {
		t.Fatal(err)
	}
	base := start(t, e)
	client := http.Client{Timeout: time.Second}
	result, err := client.Get(base + "/wmts?" + adaptertest.TileQuery)
	if err != nil {
		t.Fatalf("business timeout aborts connection before a complete XML response: %v", err)
	}
	defer testutil.Close(t, result.Body)
	data, err := io.ReadAll(result.Body)
	if err != nil || !strings.Contains(string(data), "ExceptionReport") {
		t.Fatalf("status=%d bytes=%d read-error=%v, expected complete XML error", result.StatusCode, len(data), err)
	}
}

func TestAPIProblemNegotiation(t *testing.T) {
	var calls atomic.Int32
	snapshot, err := api.NewSnapshot(api.Catalog{Title: "Demo", BaseURL: "https://public.example", CollectionPaging: &api.CollectionPaging{Provider: countingDirectory{&calls}}})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := api.New(api.Config{Catalog: api.Static(snapshot), RequireAccept: true, CustomizeProblem: func(p common.Problem) common.Problem {
		p.Type = "https://public.example/errors"
		p.Title = "Request failed"
		p.Detail = "Public detail"
		if p.Status == 500 {
			p.Status = 502
		}
		return p
	}})
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(nethttp.APIHandler(engine, "public"))
	defer host.Close()
	for _, tc := range []struct {
		query, accept string
		status        int
		reads         int32
	}{
		{"json", "text/plain", 406, 0}, {"bogus", "*/*", 400, 0}, {"json", "application/json;q=0,*/*", 406, 0}, {"json", "application/json", 502, 1},
	} {
		req, err := http.NewRequest("GET", host.URL+"/collections?f="+tc.query, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept", tc.accept)
		resp, err := host.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		testutil.Close(t, resp.Body)
		var problem common.Problem
		if err != nil || json.Unmarshal(body, &problem) != nil || strings.Contains(string(body), "private upstream") || problem.Type != "https://public.example/errors" || problem.Title != "Request failed" || problem.Detail != "Public detail" || problem.Status != tc.status || resp.StatusCode != tc.status || resp.Header.Get("Content-Type") != common.ProblemJSON || resp.Header.Get("Vary") != "Accept" || calls.Load() != tc.reads {
			t.Fatalf("%+v: %d %v %s reads=%d", tc, resp.StatusCode, resp.Header, body, calls.Load())
		}
	}
}

type countingDirectory struct{ calls *atomic.Int32 }

func (d countingDirectory) Collections(context.Context, string, api.CollectionQuery) (api.CollectionPage, error) {
	d.calls.Add(1)
	return api.CollectionPage{}, errors.New("private upstream")
}
func (d countingDirectory) Collection(context.Context, string, string) (common.Collection, error) {
	panic("unexpected collection read")
}

func start(t *testing.T, engine *server.Engine) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/wms", nethttp.Handler(engine, server.Endpoint{Protocol: owscore.WMS}))
	mux.Handle("/wmts", nethttp.Handler(engine, server.Endpoint{Protocol: owscore.WMTS}))
	mux.Handle("/ows", nethttp.Handler(engine, server.Endpoint{}))
	mux.Handle("/", nethttp.Handler(engine, server.Endpoint{Protocol: owscore.WMTS, Binding: owscore.REST}))
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "X-API-Key")
		w.Header().Add("Vary", "X-Tenant")
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

type panicBody struct{ closed int }

func (*panicBody) Read([]byte) (int, error) { panic("reader failed") }

func (b *panicBody) Close() error { b.closed++; return nil }

type brokenWriter struct {
	http.ResponseWriter
	mode string
}

func (w brokenWriter) Write([]byte) (int, error) {
	if w.mode == "panic" {
		panic("write")
	}
	return 1, io.ErrClosedPipe
}
