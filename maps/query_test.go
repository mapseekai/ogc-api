package maps_test

import (
	"context"
	"testing"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/maps"
	"github.com/mapseekai/ogc-api/response"
)

func TestPrepareRejectsThreeDimensionalCRS(t *testing.T) {
	for _, uri := range []string{common.CRS84h, "http://www.opengis.net/def/crs/EPSG/0/4979"} {
		for _, def := range []string{common.CRS84, uri} {
			s := service(t)
			s.CRS = []string{common.CRS84, uri}
			s.DefaultCRS = def
			if _, err := s.Prepare(); err == nil {
				t.Errorf("published %s with default %s", uri, def)
			}
		}
	}
}

func TestNativeBounds(t *testing.T) {
	const latlon = "http://www.opengis.net/def/crs/EPSG/0/4326"
	for _, tc := range []struct {
		name, crs, raw string
		box            []float64
		valid          bool
	}{
		{"crossing", latlon, "-10,170,10,-170", []float64{-10, 170, 10, -170}, true},
		{"latitude", latlon, "91,0,92,1", []float64{91, 0, 92, 1}, false},
		{"longitude", latlon, "0,180,1,200", []float64{0, 180, 1, 200}, false},
		{"3D CRS", common.CRS84h, "0,0,1,1", []float64{0, 0, 1, 1}, false},
		{"custom projection", "urn:test:custom", "100,400,200,500", []float64{100, 400, 200, 500}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := service(t)
			s.CRS = append(s.CRS, tc.crs)
			_, err := maps.ParseQuery(common.Query{"bbox": tc.raw, "bbox-crs": tc.crs}, s)
			if (err == nil) != tc.valid {
				t.Errorf("query %v", err)
			}
			result := maps.Result{Width: 1, Height: 1, CRS: tc.crs, BBox: tc.box, Content: response.Bytes("image/png", []byte("map"))}
			err = maps.ValidateResult(maps.Request{Limits: s.Limits, Format: "image/png", CRS: tc.crs}, result)
			if closeErr := result.Content.Close(); closeErr != nil {
				t.Error(closeErr)
			}
			if (err == nil) != tc.valid {
				t.Errorf("result %v", err)
			}
		})
	}
}

func TestMapQueryLimitsAndDefaults(t *testing.T) {
	s := service(t)
	tests := []struct {
		name          string
		query         common.Query
		valid         bool
		width, height uint64
	}{
		{"default", common.Query{}, true, 1024, 512},
		{"width only", common.Query{"width": "200"}, true, 200, 0},
		{"height only", common.Query{"height": "200"}, true, 0, 200},
		{"antimeridian", common.Query{"bbox": "170,-10,-170,10"}, true, 1024, 512},
		{"too many pixels", common.Query{"width": "8192", "height": "8192"}, false, 0, 0},
		{"zero width", common.Query{"width": "0"}, false, 0, 0},
		{"overflow", common.Query{"width": "18446744073709551616"}, false, 0, 0},
		{"unsupported CRS", common.Query{"crs": "EPSG:3857"}, false, 0, 0},
		{"invalid color", common.Query{"bgcolor": "0xZZZZZZ"}, false, 0, 0},
		{"invalid transparency", common.Query{"transparent": "1"}, false, 0, 0},
		{"unknown option", common.Query{"scale-denominator": "1000"}, false, 0, 0},
		{"zero extent", common.Query{"bbox": "0,0,0,1"}, false, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, err := maps.ParseQuery(tt.query, s)
			if (err == nil) != tt.valid {
				t.Fatalf("query returned %v", err)
			}
			if tt.valid && (request.Width != tt.width || request.Height != tt.height) {
				t.Fatal(request)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add("width=512&height=256&bbox=-1,-1,1,1")
	f.Fuzz(func(t *testing.T, raw string) {
		values, err := common.ParseQuery(raw, 2048, 32)
		if err == nil {
			_, _ = maps.ParseQuery(values, service(t))
		}
	})
}

func service(t testing.TB) maps.Service {
	t.Helper()
	result, err := (maps.Service{Renderer: maps.RendererFunc(func(context.Context, maps.Request) (maps.Result, error) { return maps.Result{}, nil }), Formats: []string{"image/png"}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	return result
}
