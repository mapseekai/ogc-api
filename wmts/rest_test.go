package wmts_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wmts"
)

func TestREST(t *testing.T) {
	router, e := wmts.NewRouter([]wmts.Template{{Pattern: "/tiles/{Layer}/{Style}/{TileMatrixSet}/{TileMatrix}/{TileCol}/{TileRow}.png", Operation: owscore.GetTile, Fixed: map[string]string{"FORMAT": "image/png"}}}, owscore.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	r, e := router.Match("/tiles/A%2FB+C/default/local/10m/3/2.png", "")
	if e != nil || r.Tile.Layer != "A/B+C" || r.Tile.TileRow != 2 {
		t.Fatal(r, e)
	}
	if _, e := router.Match("/tiles/Roads/default/local/10m/3/2.png", "TILEROW=0"); e == nil {
		t.Fatal("query overrides route")
	}
	if _, e := router.Match("/tiles/Roads/default/local/10m/3/2.png", "TILEROW=2&token=ignored"); e != nil {
		t.Fatal(e)
	}
	if _, e := wmts.NewRouter([]wmts.Template{{Pattern: "/x/{Layer}", Operation: owscore.GetTile}}, owscore.Limits{}); e == nil {
		t.Fatal("missing slots accepted")
	}
}

func TestRESTAmbiguity(t *testing.T) {
	base := wmts.Template{Pattern: "/tiles/{Layer}/{TileMatrix}/{TileCol}/{TileRow}.png", Operation: owscore.GetTile, Fixed: map[string]string{"STYLE": "default", "FORMAT": "image/png", "TILEMATRIXSET": "local"}}
	if _, e := wmts.NewRouter([]wmts.Template{base, base}, owscore.Limits{}); e == nil {
		t.Fatal("ambiguous templates accepted")
	}
}

func TestResourceMetadataDoesNotAdvertiseUnavailableFixedStyle(t *testing.T) {
	router, err := wmts.NewRouter([]wmts.Template{{Pattern: "/tiles/{Layer}/{TileMatrix}/{TileRow}/{TileCol}.png", Operation: owscore.GetTile, Fixed: map[string]string{"STYLE": "missing", "TILEMATRIXSET": "local", "FORMAT": "image/png"}}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	_, catalog := demo.Catalogs()
	if len(router.Resources("world", catalog, "https://example.test", false)) != 0 {
		t.Fatal("unavailable style was advertised")
	}
}

func TestFeatureInfoResourceTileFormat(t *testing.T) {
	_, catalog := demo.Catalogs()
	jpeg := catalog.Layers["world"]
	jpeg.Formats = []string{"image/jpeg"}
	catalog.Layers["photo"] = jpeg
	for _, tc := range []struct {
		name, format, query string
	}{
		{"omitted", "", ""},
		{"fixed", "image/jpeg", ""},
		{"query", "", "FORMAT=image%2Fjpeg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixed := map[string]string{"INFOFORMAT": "application/json"}
			if tc.format != "" {
				fixed["FORMAT"] = tc.format
			}
			template := wmts.Template{
				Pattern:   "/info/{Layer}/{Style}/{TileMatrixSet}/{TileMatrix}/{TileRow}/{TileCol}/{J}/{I}.json",
				Operation: owscore.GetFeatureInfo, Fixed: fixed, FixedQuery: tc.query,
			}
			router, err := wmts.NewRouter([]wmts.Template{template}, owscore.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"world", "photo"} {
				want := id == "photo" || tc.format == "" && tc.query == ""
				resources := router.Resources(id, catalog, "https://example.test", true)
				if want && len(resources) != 1 || !want && len(resources) != 0 {
					t.Errorf("%s advertised %+v, want available=%t", id, resources, want)
				}
				path := "/info/" + id + "/default/local/L00/0/0/0/0.json"
				if len(resources) == 1 {
					expand := strings.NewReplacer("{Style}", "default", "{TileMatrixSet}", "local", "{TileMatrix}", "L00", "{TileRow}", "0", "{TileCol}", "0", "{J}", "0", "{I}", "0")
					location, query, _ := strings.Cut(expand.Replace(resources[0].Template), "?")
					if location != "https://example.test"+path || query != tc.query || resources[0].Format != "application/json" {
						t.Fatal(resources[0])
					}
				}
				req, err := router.Match(path, tc.query)
				if err != nil {
					t.Fatal(err)
				}
				if err := catalog.ValidateInfo(t.Context(), req.FeatureInfo); (err == nil) != want {
					t.Errorf("%s validation %v, want available=%t", id, err, want)
				}
			}
		})
	}
}

func TestFixedResourcesUseCatalogMatrixLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields map[string]string
		info   bool
		want   bool
	}{
		{"valid", map[string]string{"TILEMATRIX": "L00"}, false, true},
		{"missing matrix", map[string]string{"TILEMATRIX": "missing"}, false, false},
		{"missing set", map[string]string{"TILEMATRIXSET": "missing"}, false, false},
		{"valid limits", map[string]string{"TILEMATRIX": "10m", "TILEROW": "1", "TILECOL": "1"}, false, true},
		{"outside layer limits", map[string]string{"TILEMATRIX": "10m", "TILEROW": "0"}, false, false},
		{"outside all matrices", map[string]string{"TILEROW": "100"}, false, false},
		{"invalid row", map[string]string{"TILEROW": "-1"}, false, false},
		{"pixel boundary", map[string]string{"TILEMATRIX": "10m", "I": "511", "J": "127"}, true, true},
		{"pixel overflow", map[string]string{"TILEMATRIX": "10m", "I": "512"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, catalog := demo.Catalogs()
			fixed := maps.Clone(tc.fields)
			op := owscore.GetTile
			pattern := "/tiles/{Layer}/{Style}/{TileMatrixSet}/{TileMatrix}/{TileRow}/{TileCol}.png"
			fixed["FORMAT"] = "image/png"
			if tc.info {
				op = owscore.GetFeatureInfo
				pattern += "/{I}/{J}.json"
				delete(fixed, "FORMAT")
				fixed["INFOFORMAT"] = "application/json"
			}
			for _, slot := range []string{"TileMatrixSet", "TileMatrix", "TileRow", "TileCol", "I", "J"} {
				if _, ok := fixed[strings.ToUpper(slot)]; ok {
					pattern = strings.ReplaceAll(pattern, "{"+slot+"}", "fixed"+slot)
				}
			}
			router, err := wmts.NewRouter([]wmts.Template{{Pattern: pattern, Operation: op, Fixed: fixed}}, owscore.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(router.Resources("world", catalog, "https://example.test", true)) > 0; got != tc.want {
				t.Fatalf("advertised=%t want=%t", got, tc.want)
			}
		})
	}
}

func TestFixedMatrixRemovedFromLayerLimitsIsNotAdvertised(t *testing.T) {
	_, catalog := demo.Catalogs()
	delete(catalog.Layers["world"].MatrixSets["local"].Limits, "L00")
	router, err := wmts.NewRouter([]wmts.Template{{Pattern: "/tiles/{Layer}/{Style}/{TileMatrixSet}/{TileRow}/{TileCol}.png", Operation: owscore.GetTile, Fixed: map[string]string{"FORMAT": "image/png", "TILEMATRIX": "L00"}}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(router.Resources("world", catalog, "https://example.test", false)) != 0 {
		t.Fatal("unlisted matrix advertised")
	}
}

func TestRESTCandidateCountDoesNotIncreaseAllocations(t *testing.T) {
	allocations := func(count int) float64 {
		templates := make([]wmts.Template, count)
		for i := range templates {
			templates[i] = wmts.Template{Pattern: fmt.Sprintf("/tiles/{Layer}/{TileMatrix}/{TileRow}/{TileCol}/r%d.png", i), Operation: owscore.GetTile, Fixed: map[string]string{"FORMAT": "image/png", "STYLE": "default", "TILEMATRIXSET": "local"}}
		}
		router, err := wmts.NewRouter(templates, owscore.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("/tiles/world/L00/0/0/r%d.png", count-1)
		return testing.AllocsPerRun(100, func() {
			if _, err := router.Match(path, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	one, many := allocations(1), allocations(256)
	if many > one+2 {
		t.Fatalf("allocations grow with unmatched routes: one=%.1f many=%.1f", one, many)
	}
}

func BenchmarkRESTRouteScale(b *testing.B) {
	for _, count := range []int{1, 16, 256} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			templates := make([]wmts.Template, count)
			for i := range templates {
				templates[i] = wmts.Template{
					Pattern:   fmt.Sprintf("/r%d/{Layer}/{Style}/{TileMatrixSet}/{TileMatrix}/{TileRow}/{TileCol}.png", i),
					Operation: owscore.GetTile, Fixed: map[string]string{"FORMAT": "image/png"},
				}
			}
			router, err := wmts.NewRouter(templates, owscore.Limits{})
			if err != nil {
				b.Fatal(err)
			}
			path := fmt.Sprintf("/r%d/world/default/local/L00/0/0.png", count-1)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := router.Match(path, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func FuzzRESTMatch(f *testing.F) {
	router, err := wmts.NewRouter([]wmts.Template{{Pattern: "/tiles/pre-{Layer}-end/{TileMatrix}/{TileCol}/{TileRow}.png", Operation: owscore.GetTile, Fixed: map[string]string{"STYLE": "default", "TILEMATRIXSET": "local", "FORMAT": "image/png"}}}, owscore.Limits{MaxQueryBytes: 4096, MaxPathBytes: 4096})
	if err != nil {
		f.Fatal(err)
	}
	for _, path := range []string{"/tiles/pre-A%2FB+C-end/L00/0/0.png", "/tiles/pre-%-end/L00/0/0.png", "/tiles/pre--end/L00/0/0.png", ""} {
		f.Add(path, "")
	}
	f.Add("/tiles/pre-world-end/L00/0/0.png", "style=default&rev=42")
	f.Fuzz(func(t *testing.T, path, query string) {
		r, err := router.Match(path, query)
		if err == nil && (r.Tile == nil || r.Tile.Layer == "") {
			t.Fatal("matched without tile identity")
		}
	})
}
