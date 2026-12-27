package wcs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

func TestGeoTIFFRoundTrip(t *testing.T) {
	for _, tool := range []string{"gdal_create", "gdalinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s unavailable", tool)
		}
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.tif")
	if log, err := exec.CommandContext(t.Context(), "gdal_create", "-of", "GTiff", "-ot", "Int16", "-outsize", "3", "2", "-a_srs", "EPSG:4326", "-a_ullr", "150", "-41", "153", "-43", "-burn", "137", source).CombinedOutput(); err != nil {
		t.Fatalf("create GeoTIFF: %v %s", err, log)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	s := newService(t, func(_ context.Context, window wcs.Window) (response.Payload, error) {
		want := wcs.Grid{Bounds: wcs.Bounds{MinX: 150, MinY: -43, MaxX: 153, MaxY: -41}, Width: 3, Height: 2}
		if window.Grid != want || window.CRS != "EPSG:4326" {
			t.Fatalf("window: %+v", window)
		}
		return response.Stream("image/tiff", io.NopCloser(bytes.NewReader(data)), int64(len(data))), nil
	})
	plan := s.Handle(t.Context(), http.MethodGet, coverageQuery+"&BBOX=150,-43,153,-41&RESX=1&RESY=1")
	body := readPlan(t, plan)
	if plan.Status != 200 || plan.Headers["Content-Type"] != "image/tiff" || !bytes.Equal(body, data) {
		t.Fatalf("unexpected raster response %d, %d bytes", plan.Status, len(body))
	}
	path := filepath.Join(dir, "output.tif")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "gdalinfo", "-json", "-stats", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Size         [2]int
		GeoTransform [6]float64
		Bands        []struct {
			Mean float64
			Type string
		}
	}
	if err := json.Unmarshal(out, &info); err != nil {
		t.Fatal(err)
	}
	if info.Size != [2]int{3, 2} || info.GeoTransform != [6]float64{150, 1, 0, -41, 0, -1} || len(info.Bands) != 1 || info.Bands[0].Mean != 137 || info.Bands[0].Type != "Int16" {
		t.Fatalf("raster metadata: %+v", info)
	}
}

func TestServiceValidatesConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*wcs.Config)
	}{
		{"no reader", func(cfg *wcs.Config) { cfg.Reader = nil }},
		{"no coverage", func(cfg *wcs.Config) { cfg.Coverages = nil }},
		{"invalid XML ID", func(cfg *wcs.Config) { cfg.Coverages[0].ID = "grid\ufffe" }},
		{"invalid XML format", func(cfg *wcs.Config) { cfg.Coverages[0].Formats[0].Name = "TIFF\uffff" }},
		{"invalid XML CRS", func(cfg *wcs.Config) { cfg.Coverages[0].NativeCRS = "local\ufffe" }},
		{"duplicate IDs", func(cfg *wcs.Config) { cfg.Coverages = append(cfg.Coverages, cfg.Coverages[0]) }},
		{"relative operation URL", func(cfg *wcs.Config) { cfg.Endpoint = "/wcs" }},
		{"conflicting operation URL", func(cfg *wcs.Config) { cfg.Endpoint += "&rEqueSt=DescribeCoverage" }},
		{"outside WGS84 metadata", func(cfg *wcs.Config) { cfg.Coverages[0].WGS84Bounds.MaxX = 181 }},
		{"outside native latitude", func(cfg *wcs.Config) { cfg.Coverages[0].NativeGrid.Bounds.MaxY = 120 }},
		{"empty pixel grid", func(cfg *wcs.Config) { cfg.Coverages[0].NativeGrid.Height = 0 }},
		{"duplicate formats", func(cfg *wcs.Config) {
			c := &cfg.Coverages[0]
			c.Formats = append(c.Formats, c.Formats[0])
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(unexpectedRead(t))
			tc.alter(&cfg)
			if _, err := wcs.New(cfg); err == nil {
				t.Fatal("expected invalid configuration to be rejected")
			}
		})
	}
}

func TestServicePayloadOwnership(t *testing.T) {
	fixtureErr := errors.New("internal provider path /private/file")
	for _, tc := range []struct {
		name      string
		mediaType string
		readErr   error
		cancel    bool
		status    int
	}{
		{"success", "image/tiff", nil, false, 200},
		{"reader failure", "image/tiff", fixtureErr, false, 500},
		{"wrong media type", "image/png", nil, false, 500},
		{"canceled at handover", "image/tiff", nil, true, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			body := &watchedBody{Reader: strings.NewReader("tiff")}
			s := newService(t, func(_ context.Context, _ wcs.Window) (response.Payload, error) {
				if tc.cancel {
					cancel()
				}
				return response.Stream(tc.mediaType, body, response.UnknownLength), tc.readErr
			})
			plan := s.Handle(ctx, http.MethodGet, validQuery)
			if tc.status == 200 {
				if body.closes != 0 || plan.Status != 200 || string(readPlan(t, plan)) != "tiff" {
					t.Fatalf("successful plan did not keep the payload open until send: %+v, closes = %d", plan, body.closes)
				}
			} else {
				if body.closes != 1 {
					t.Fatalf("failed payload closes = %d before the exception is sent, want 1", body.closes)
				}
				serialized := checkException(t, plan, tc.status, "NoApplicableCode", "")
				if strings.Contains(serialized, fixtureErr.Error()) || (tc.readErr != nil && !errors.Is(plan.ProtocolError, tc.readErr)) {
					t.Fatal("provider error should be diagnostic only")
				}
			}
			if err := plan.Finish(0, nil); err != nil || body.closes != 1 {
				t.Fatalf("Finish twice: error = %v, closes = %d", err, body.closes)
			}
		})
	}
}

func TestCoverageStreamUsesCallerContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	body := &watchedBody{Reader: strings.NewReader("encoded")}
	s := newService(t, func(readerCtx context.Context, _ wcs.Window) (response.Payload, error) {
		if readerCtx != ctx {
			t.Fatal("reader did not receive the caller context")
		}
		return response.Stream("image/tiff", body, 7), nil
	})
	plan := s.Handle(ctx, http.MethodGet, validQuery)
	if plan.Status != 200 {
		t.Fatal(plan.ProtocolError)
	}
	cancel()
	n, err := plan.Body.Read(make([]byte, 7))
	if finish := plan.Finish(int64(n), err); !errors.Is(finish, context.Canceled) || n != 0 || body.closes != 1 {
		t.Fatalf("canceled stream read %d bytes, error = %v, closes = %d", n, finish, body.closes)
	}
}

func newService(t testing.TB, reader wcs.Reader) *wcs.Service {
	t.Helper()
	s, err := wcs.New(testConfig(reader))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testConfig(reader wcs.Reader) wcs.Config {
	bounds := wcs.Bounds{MinX: 150, MinY: -43, MaxX: 154, MaxY: -41}
	return wcs.Config{
		Service:  owscore.Service{Title: "Samples & elevation", Keywords: []string{"terrain"}},
		Endpoint: "https://maps.example/wcs?scope=public&tag=a%26b",
		Reader:   reader,
		Limits:   owscore.Limits{MaxImageWidth: 8, MaxImageHeight: 8, MaxImagePixels: 12},
		Coverages: []wcs.Coverage{{
			ID: "elevation", Title: "Elevation <survey>", Description: "Native elevations",
			WGS84Bounds: bounds,
			NativeCRS:   "EPSG:4326",
			NativeGrid:  wcs.Grid{Bounds: bounds, Width: 4, Height: 2},
			Range:       wcs.RangeSet{Name: "height", Title: "Terrain heights", NoData: "-9999"},
			Formats:     []wcs.Format{{Name: "GeoTIFF", MediaType: "image/tiff"}},
		}},
	}
}

func unexpectedRead(t testing.TB) wcs.Reader {
	t.Helper()
	return func(context.Context, wcs.Window) (response.Payload, error) {
		t.Fatal("coverage reader was called")
		return response.Payload{}, nil
	}
}

func readPlan(t testing.TB, plan *response.Plan) []byte {
	t.Helper()
	data, err := io.ReadAll(plan.Body)
	if err := plan.Finish(int64(len(data)), err); err != nil {
		t.Fatal(err)
	}
	return data
}

type watchedBody struct {
	io.Reader
	closes   int
	closeErr error
}

func (b *watchedBody) Close() error {
	b.closes++
	return b.closeErr
}
