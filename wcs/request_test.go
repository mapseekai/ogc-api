package wcs_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/internal/testutil"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

const (
	coverageQuery = "SERVICE=WCS&REQUEST=GetCoverage&VERSION=1.0.0&COVERAGE=elevation&CRS=EPSG:4326&FORMAT=GeoTIFF"
	validQuery    = coverageQuery + "&BBOX=150,-42,151,-41&WIDTH=1&HEIGHT=1"
)

func TestGetCoverageWindows(t *testing.T) {
	for _, tc := range []struct {
		name  string
		query string
		grid  wcs.Grid
	}{
		{"single pixel longitude first", validQuery,
			wcs.Grid{Bounds: wcs.Bounds{MinX: 150, MinY: -42, MaxX: 151, MaxY: -41}, Width: 1, Height: 1}},
		{"non square partial overlap", coverageQuery + "&BBOX=149,-44,155,-41&WIDTH=3&HEIGHT=2",
			wcs.Grid{Bounds: wcs.Bounds{MinX: 149, MinY: -44, MaxX: 155, MaxY: -41}, Width: 3, Height: 2}},
		{"resolution extends east and south", coverageQuery + "&BBOX=150,-43,152.1,-41&RESX=0.6&RESY=0.75",
			wcs.Grid{Bounds: wcs.Bounds{MinX: 150, MinY: -43.25, MaxX: 152.4, MaxY: -41}, Width: 4, Height: 3}},
		{"decimal alignment", coverageQuery + "&BBOX=150.1,-42.3,150.3,-42.1&RESX=0.1&RESY=0.1",
			wcs.Grid{Bounds: wcs.Bounds{MinX: 150.1, MinY: -42.3, MaxX: 150.3, MaxY: -42.1}, Width: 2, Height: 2}},
		{"encoded comma and media type", strings.ReplaceAll(strings.Replace(validQuery, "FORMAT=GeoTIFF", "FORMAT=image%2Ftiff", 1), ",", "%2C") + "&RESPONSE_CRS=EPSG:4326&INTERPOLATION=nearest+neighbor",
			wcs.Grid{Bounds: wcs.Bounds{MinX: 150, MinY: -42, MaxX: 151, MaxY: -41}, Width: 1, Height: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var read wcs.Window
			var calls int
			service := newService(t, func(_ context.Context, window wcs.Window) (response.Payload, error) {
				read = window
				calls++
				return response.Bytes("image/tiff", []byte("TIFF bytes from provider")), nil
			})
			plan := service.Handle(t.Context(), http.MethodGet, tc.query)
			body := readPlan(t, plan)
			if plan.Status != 200 || plan.Headers["Content-Type"] != "image/tiff" || string(body) != "TIFF bytes from provider" {
				t.Fatalf("plan = %d %v %s", plan.Status, plan.Headers, body)
			}
			want := wcs.Window{CoverageID: "elevation", CRS: "EPSG:4326", Grid: tc.grid, Format: wcs.Format{Name: "GeoTIFF", MediaType: "image/tiff"}}
			if calls != 1 || read != want {
				t.Fatalf("reader called %d times with %+v, want once with %+v", calls, read, want)
			}
		})
	}
}

func TestResolutionAcrossZero(t *testing.T) {
	for _, tc := range []struct {
		name, bbox, spacing string
		size, limit         uint64
		start, end          float64
		extend              bool
	}{
		{"aligned", "-1.1,-0.1,0.1,1.1", "0.1", 12, 12, -1.1, 0.1, false},
		{"rounded inputs", "-1.37,-0.34,0.34,1.37", "0.57", 3, 3, -1.37, 0.34, false},
		{"extend", "-1.1,-0.10001,0.10001,1.1", "0.1", 13, 13, -1.1, 0.10001, true},
		{"over limit", "-1.1,-0.10001,0.10001,1.1", "0.1", 13, 12, -1.1, 0.10001, true},
		{"just over", "-1.37,-0.34000000000001,0.34000000000001,1.37", "0.57", 4, 3, -1.37, 0.34000000000001, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got wcs.Grid
			cfg := testConfig(func(_ context.Context, w wcs.Window) (response.Payload, error) {
				got = w.Grid
				return response.Bytes("image/tiff", []byte("image")), nil
			})
			bounds := wcs.Bounds{MinX: -2, MinY: -2, MaxX: 2, MaxY: 2}
			cfg.Coverages[0].WGS84Bounds = bounds
			cfg.Coverages[0].NativeGrid.Bounds = bounds
			cfg.Limits.MaxImageWidth, cfg.Limits.MaxImageHeight = tc.limit, tc.limit
			cfg.Limits.MaxImagePixels = tc.limit * tc.limit
			s, err := wcs.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			p := s.Handle(t.Context(), http.MethodGet, coverageQuery+"&BBOX="+tc.bbox+"&RESX="+tc.spacing+"&RESY="+tc.spacing)
			body := readPlan(t, p)
			if tc.size > tc.limit {
				if p.Status != 400 || got != (wcs.Grid{}) || !strings.Contains(string(body), `locator="RESX"`) {
					t.Fatal(p.Status, got, string(body))
				}
				return
			}
			if p.Status != 200 || got.Width != tc.size || got.Height != tc.size || got.Bounds.MinX != tc.start || got.Bounds.MaxY != -tc.start {
				t.Fatal(p.Status, got, string(body))
			}
			if tc.extend {
				if got.Bounds.MaxX <= tc.end || got.Bounds.MinY >= -tc.end {
					t.Fatal("grid does not extend past partial cells", got.Bounds)
				}
			} else if got.Bounds.MaxX != tc.end || got.Bounds.MinY != -tc.end {
				t.Fatal("aligned extent changed", got.Bounds)
			}
		})
	}
}

func TestGetCoverageRequestErrors(t *testing.T) {
	service := newService(t, func(context.Context, wcs.Window) (response.Payload, error) {
		t.Fatal("coverage reader called for invalid request")
		return response.Payload{}, nil
	})
	for _, tc := range []struct {
		name, query, code, locator string
		status                     int
	}{
		{"missing service", strings.TrimPrefix(validQuery, "SERVICE=WCS&"), "MissingParameterValue", "SERVICE", 400},
		{"unknown operation", "SERVICE=WCS&REQUEST=GetData", "OperationNotSupported", "REQUEST", 400},
		{"missing version", strings.ReplaceAll(validQuery, "&VERSION=1.0.0", ""), "MissingParameterValue", "VERSION", 400},
		{"wrong version", strings.ReplaceAll(validQuery, "VERSION=1.0.0", "VERSION=2.0.1"), "InvalidParameterValue", "VERSION", 400},
		{"missing coverage", strings.ReplaceAll(validQuery, "&COVERAGE=elevation", ""), "MissingParameterValue", "COVERAGE", 400},
		{"unknown coverage", strings.ReplaceAll(validQuery, "COVERAGE=elevation", "COVERAGE=hidden"), "CoverageNotDefined", "COVERAGE", 404},
		{"multiple coverages", strings.ReplaceAll(validQuery, "COVERAGE=elevation", "COVERAGE=elevation,hidden"), "InvalidParameterValue", "COVERAGE", 400},
		{"duplicate coverage", validQuery + "&coverage=elevation", "InvalidParameterValue", "COVERAGE", 400},
		{"unsupported CRS", strings.ReplaceAll(validQuery, "CRS=EPSG:4326", "CRS=EPSG:3857"), "InvalidParameterValue", "CRS", 400},
		{"unsupported response CRS", validQuery + "&RESPONSE_CRS=EPSG:3857", "InvalidParameterValue", "RESPONSE_CRS", 400},
		{"missing bbox", coverageQuery + "&WIDTH=1&HEIGHT=1", "MissingParameterValue", "BBOX", 400},
		{"non finite bbox", coverageQuery + "&BBOX=150,-42,NaN,-41&WIDTH=1&HEIGHT=1", "InvalidParameterValue", "BBOX", 400},
		{"reversed bbox", coverageQuery + "&BBOX=151,-42,150,-41&WIDTH=1&HEIGHT=1", "InvalidParameterValue", "BBOX", 400},
		{"edge touch", coverageQuery + "&BBOX=154,-42,155,-41&WIDTH=1&HEIGHT=1", "InvalidParameterValue", "BBOX", 400},
		{"outside the coverage", coverageQuery + "&BBOX=10,20,12,22&WIDTH=1&HEIGHT=1", "InvalidParameterValue", "BBOX", 400},
		{"unphysical longitude", coverageQuery + "&BBOX=150,-42,181,-41&WIDTH=1&HEIGHT=1", "InvalidParameterValue", "BBOX", 400},
		{"unphysical latitude", coverageQuery + "&BBOX=150,-91,151,-41&WIDTH=1&HEIGHT=1", "InvalidParameterValue", "BBOX", 400},
		{"resolution pads past world", coverageQuery + "&BBOX=150,-42,179,-41&RESX=16&RESY=1", "InvalidParameterValue", "RESX", 400},
		{"unsupported format", strings.ReplaceAll(validQuery, "FORMAT=GeoTIFF", "FORMAT=PNG"), "InvalidFormat", "FORMAT", 400},
		{"empty exception format", validQuery + "&EXCEPTIONS=", "InvalidParameterValue", "EXCEPTIONS", 400},
		{"unsupported interpolation", validQuery + "&INTERPOLATION=bilinear", "InvalidParameterValue", "INTERPOLATION", 400},
		{"unsupported time subset", validQuery + "&TIME=2024-01-01", "InvalidParameterValue", "TIME", 400},
		{"missing size", coverageQuery + "&BBOX=150,-42,151,-41", "MissingParameterValue", "WIDTH", 400},
		{"missing height", coverageQuery + "&BBOX=150,-42,151,-41&WIDTH=1", "MissingParameterValue", "HEIGHT", 400},
		{"missing resy", coverageQuery + "&BBOX=150,-42,151,-41&RESX=0.25", "MissingParameterValue", "RESY", 400},
		{"conflicting size modes", validQuery + "&RESX=0.5&RESY=0.5", "InvalidParameterValue", "RESX", 400},
		{"empty size conflicts", validQuery + "&RESX=", "InvalidParameterValue", "RESX", 400},
		{"zero width", coverageQuery + "&BBOX=150,-42,151,-41&WIDTH=0&HEIGHT=1", "InvalidParameterValue", "WIDTH", 400},
		{"zero resolution", coverageQuery + "&BBOX=150,-42,151,-41&RESX=0&RESY=1", "InvalidParameterValue", "RESX", 400},
		{"resolution too small", coverageQuery + "&BBOX=150,-42,151,-41&RESX=1e-300&RESY=1", "InvalidParameterValue", "RESX", 400},
		{"oversize unsigned request", coverageQuery + "&BBOX=150,-42,151,-41&WIDTH=18446744073709551615&HEIGHT=2", "InvalidParameterValue", "WIDTH", 400},
		{"pixel budget", coverageQuery + "&BBOX=150,-42,151,-41&WIDTH=5&HEIGHT=3", "InvalidParameterValue", "WIDTH", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := service.Handle(t.Context(), http.MethodGet, tc.query)
			checkException(t, plan, tc.status, tc.code, tc.locator)
		})
	}
}

func FuzzGetCoverageKVP(f *testing.F) {
	service := newService(f, func(context.Context, wcs.Window) (response.Payload, error) {
		return response.Bytes("image/tiff", []byte("data")), nil
	})
	f.Add(validQuery)
	f.Add(validQuery + "&Width=2&RESX=")
	f.Add(coverageQuery + "&BBOX=%2C-42,151,-41&RESX=1e999&RESY=1")
	f.Fuzz(func(t *testing.T, rawQuery string) {
		plan := service.Handle(t.Context(), http.MethodGet, rawQuery)
		defer testutil.Finish(t, plan)
		if _, err := io.Copy(io.Discard, plan.Body); err != nil {
			t.Fatal(err)
		}
	})
}
