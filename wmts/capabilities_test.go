package wmts_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wmts"
)

func TestZeroMaximumPublication(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		size                     uint64
		second, omitSecond, fail bool
		first                    wmts.MatrixLimits
	}{
		{"one tile", 1, false, false, false, wmts.MatrixLimits{}},
		{"full pyramid", 1, true, false, false, wmts.MatrixLimits{}},
		{"missing level", 1, true, true, true, wmts.MatrixLimits{}},
		{"first tile", 2, false, false, true, wmts.MatrixLimits{}},
		{"first row", 2, false, false, true, wmts.MatrixLimits{MaxTileCol: 1}},
		{"first column", 2, false, false, true, wmts.MatrixLimits{MaxTileRow: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, c := demo.Catalogs()
			grid := c.MatrixSets["local"].Matrices
			m := grid["L00"]
			m.MatrixWidth, m.MatrixHeight = tc.size, tc.size
			grid["L00"] = m
			limits := c.Layers["world"].MatrixSets["local"].Limits
			limits["L00"] = tc.first
			if !tc.second {
				delete(grid, "10m")
			}
			if !tc.second || tc.omitSecond {
				delete(limits, "10m")
			} else {
				limits["10m"] = wmts.MatrixLimits{MaxTileRow: 2, MaxTileCol: 4}
			}
			if err := c.Check(); err != nil {
				t.Fatal(err)
			}
			o := wmts.CapabilitiesOptions{Endpoint: "https://example.test/wmts"}
			data, err := wmts.EncodeCapabilities(c, o)
			if tc.fail {
				if err == nil || data != nil {
					t.Error("published an unrepresentable range")
				}
				o.Sections = []string{"ServiceIdentification"}
				if _, err := wmts.EncodeCapabilities(c, o); err != nil {
					t.Fatal(err)
				}
			} else if err != nil || bytes.Contains(data, []byte("TileMatrixSetLimits")) || !bytes.Contains(data, []byte("<TileMatrixSetLink>")) {
				t.Fatalf("whole grid not published correctly: %v", err)
			}
			for _, p := range [][2]uint64{{0, 0}, {0, 1}, {1, 0}} {
				req := wmts.TileRequest{Layer: "world", Style: "default", Format: "image/png", TileMatrixSet: "local", TileMatrix: "L00", TileRow: p[0], TileCol: p[1]}
				_, err := c.ValidateTile(t.Context(), &req)
				want := p[0] <= tc.first.MaxTileRow && p[1] <= tc.first.MaxTileCol
				if (err == nil) != want {
					t.Errorf("tile %v: %v", p, err)
				}
			}
		})
	}
}

func TestRESTPublicationBase(t *testing.T) {
	cfg, err := demo.Config("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	router, err := wmts.NewRouter(cfg.RESTTemplates, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	_, catalog := demo.Catalogs()
	for _, suffix := range []string{"?", "#", "?fixed=one", "#fragment", "%3F%23", ""} {
		base := "https://example.test/root" + suffix
		valid := !strings.ContainsAny(suffix, "?#")
		data, err := wmts.EncodeCapabilities(catalog, wmts.CapabilitiesOptions{Endpoint: cfg.WMTSURL, PublicBaseURL: base, Router: router})
		resources := router.Resources("world", catalog, base, false)
		if (err == nil) != valid || (len(resources) > 0) != valid || valid && !bytes.Contains(data, []byte(base+"/tiles/")) {
			t.Errorf("base=%q err=%v resources=%v", base, err, resources)
		}
	}
}

func TestFixedResourceQuery(t *testing.T) {
	_, tiles := demo.Catalogs()
	tpl := wmts.Template{Pattern: "/tiles/{Layer}/{TileMatrixSet}/{TileMatrix}/{TileRow}/{TileCol}.png", Operation: owscore.GetTile, Fixed: map[string]string{"FORMAT": "image/png", "STYLE": "default"}, FixedQuery: "style=default&rev=42&label=雪%25%26"}
	router, err := wmts.NewRouter([]wmts.Template{tpl}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	tpl.Fixed["FORMAT"] = "unknown"
	tiles.Layers["another"] = tiles.Layers["world"]
	opts := wmts.CapabilitiesOptions{Endpoint: "https://example.test/wmts", PublicBaseURL: "https://example.test", Router: router}
	data, err := wmts.EncodeCapabilities(tiles, opts)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Resources []struct {
			Template string `xml:"template,attr"`
		} `xml:"Contents>Layer>ResourceURL"`
	}
	if err = xml.Unmarshal(data, &doc); err != nil || len(doc.Resources) != 2 || !bytes.Contains(data, []byte("style=default&amp;rev=42&amp;")) {
		t.Fatalf("%v %s", err, data)
	}
	for i, name := range []string{"another", "world"} {
		resources := router.Resources(name, tiles, opts.PublicBaseURL, false)
		if len(resources) != 1 || resources[0].Template != doc.Resources[i].Template || !strings.Contains(resources[0].Template, "/tiles/"+name+"/") {
			t.Errorf("layer %s: %v", name, resources)
		}
	}
	raw := doc.Resources[1].Template
	if !strings.HasSuffix(raw, "?style=default&rev=42&label=%E9%9B%AA%25%26") {
		t.Fatal(raw)
	}
	path, query, _ := strings.Cut(strings.TrimPrefix(raw, opts.PublicBaseURL), "?")
	path = strings.NewReplacer("{TileMatrixSet}", "local", "{TileMatrix}", "L00", "{TileRow}", "0", "{TileCol}", "0").Replace(path)
	req, err := router.Match(path, query)
	if err != nil || req.Tile.Style != "default" {
		t.Fatal(req, err)
	}
	if _, err = tiles.ValidateTile(t.Context(), req.Tile); err != nil {
		t.Fatal(err)
	}
	if _, err = router.Match(path, "rev=43"); err == nil {
		t.Fatal("fixed query overridden")
	}
	for _, base := range []string{"https://example.test/?x=1", "https://example.test/#x", "https://user@example.test", "relative"} {
		bad := opts
		bad.PublicBaseURL = base
		if _, err = wmts.EncodeCapabilities(tiles, bad); err == nil || len(router.Resources("world", tiles, base, false)) != 0 {
			t.Fatal(base)
		}
	}
	opts.Limits.MaxCapabilitiesBytes = len(data) - 1
	if _, err = wmts.EncodeCapabilities(tiles, opts); err == nil {
		t.Fatal("over budget")
	}
	for _, bad := range []string{"style=night", "rev=1&Rev=2", "r=%zz", "a={Layer}", "a=%7BLayer%7D", "rev=x#fragment", "a=%00", "tilecol=1", "a=b&&d=f", "?a=b", "rev=x%0A", "access_token=value", "%6Bey=value", "service=WMTS"} {
		t.Run(bad, func(t *testing.T) {
			tc := tpl
			tc.FixedQuery = bad
			if _, err := wmts.NewRouter([]wmts.Template{tc}, owscore.Limits{}); err == nil {
				t.Fatal("invalid query accepted")
			}
		})
	}
}

func TestFixedQueryDimensionMatchesTileValidation(t *testing.T) {
	_, catalog := demo.Catalogs()
	layer := catalog.Layers["world"]
	layer.Dimensions = map[string]owscore.Dimension{"Time": {Default: "2026-01-01", Values: []string{"2026-01-01"}}}
	catalog.Layers["world"] = layer
	for _, tc := range []struct {
		value string
		valid bool
	}{{"wrong", false}, {"2026-01-01", true}, {"default", true}} {
		t.Run(tc.value, func(t *testing.T) {
			query := "tIME=" + tc.value + "&rev=42"
			router, err := wmts.NewRouter([]wmts.Template{{
				Pattern:   "/tiles/{Layer}/{Style}/{TileMatrixSet}/{TileMatrix}/{TileRow}/{TileCol}.png",
				Operation: owscore.GetTile, Fixed: map[string]string{"FORMAT": "image/png"}, FixedQuery: query,
			}}, owscore.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			doc, err := wmts.EncodeCapabilities(catalog, wmts.CapabilitiesOptions{Endpoint: "https://example.test/wmts", PublicBaseURL: "https://example.test", Router: router})
			if err != nil {
				t.Fatal(err)
			}
			req, err := router.Match("/tiles/world/default/local/L00/0/0.png", query)
			if err != nil {
				t.Fatal(err)
			}
			_, tileErr := catalog.ValidateTile(t.Context(), req.Tile)
			published := bytes.Contains(doc, []byte("tIME="+tc.value+"&amp;rev=42"))
			if published != tc.valid || (tileErr == nil) != tc.valid {
				t.Fatalf("published=%t, tile error=%v", published, tileErr)
			}
		})
	}
}

func TestUnknownFixedMatrixIsNotAdvertised(t *testing.T) {
	_, tiles := demo.Catalogs()
	router, err := wmts.NewRouter([]wmts.Template{{
		Pattern:   "/tiles/{Layer}/{Style}/{TileMatrixSet}/{TileRow}/{TileCol}.png",
		Operation: owscore.GetTile,
		Fixed:     map[string]string{"FORMAT": "image/png", "TILEMATRIX": "does-not-exist"},
	}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := wmts.EncodeCapabilities(tiles, wmts.CapabilitiesOptions{
		Endpoint: "https://example.test/wmts", PublicBaseURL: "https://example.test", Router: router,
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err := router.Match("/tiles/world/default/local/0/0.png", "")
	if err != nil {
		t.Fatal(err)
	}
	_, tileErr := tiles.ValidateTile(context.Background(), request.Tile)
	if tileErr == nil {
		t.Fatal("fixture should identify an unknown matrix")
	}
	if bytes.Contains(data, []byte("ResourceURL")) {
		t.Fatalf("capabilities advertises an unusable route: fixed-matrix=%q request-error=%v", request.Tile.TileMatrix, tileErr)
	}
}

func TestSelectedSectionsDoNotIncludeMetadataURL(t *testing.T) {
	_, catalog := demo.Catalogs()
	router, err := wmts.NewRouter([]wmts.Template{{Pattern: "/wmts/capabilities.xml", Operation: owscore.GetCapabilities}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sections := range [][]string{nil, {"All"}, {"Contents"}, {}} {
		data, err := wmts.EncodeCapabilities(catalog, wmts.CapabilitiesOptions{Endpoint: "https://example.invalid/wmts?", PublicBaseURL: "https://example.invalid", Router: router, Sections: sections})
		if err != nil {
			t.Fatal(err)
		}
		want := sections == nil || len(sections) == 1 && sections[0] == "All"
		if strings.Contains(string(data), "ServiceMetadataURL") != want {
			t.Fatalf("sections %v: %s", sections, data)
		}
	}
}

func TestAllAliasEncodesCompleteCapabilities(t *testing.T) {
	_, catalog := demo.Catalogs()
	var previous []byte
	for _, section := range []string{"All", "all"} {
		request, err := wmts.Parse("SERVICE=WMTS&REQUEST=GetCapabilities&SECTIONS="+section, owscore.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		data, err := wmts.EncodeCapabilities(catalog, wmts.CapabilitiesOptions{Endpoint: "https://example.invalid/wmts?", Sections: request.Capabilities.Sections})
		if err != nil || !bytes.Contains(data, []byte("<Contents>")) {
			t.Fatal(string(data), err)
		}
		if previous != nil && !bytes.Equal(previous, data) {
			t.Fatal("all alias changed the capabilities document")
		}
		previous = data
	}
}

func TestCapabilitiesLayerBoundsAndMatrixOrder(t *testing.T) {
	const vector = "application/vnd.mapbox-vector-tile"
	ids := []string{"0", "1", "2", "10", "30", "regional"}
	grid := wmts.MatrixSet{CRS: "EPSG:3857", Matrices: make(map[string]wmts.Matrix)}
	for i, id := range ids {
		grid.Matrices[id] = wmts.Matrix{
			ScaleDenominator: 1e6 / float64(i+1), TileWidth: 256, TileHeight: 256,
			MatrixWidth: 1 << 30, MatrixHeight: 1 << 30,
		}
	}
	matrix := grid.Matrices["1"]
	matrix.TileWidth, matrix.TileHeight = 512, 512
	grid.Matrices["1"] = matrix
	link := wmts.MatrixLink{Limits: map[string]wmts.MatrixLimits{
		"0": {MaxTileCol: 1, MaxTileRow: 1}, "2": {MaxTileCol: 1, MaxTileRow: 1}, "10": {MaxTileCol: 1, MaxTileRow: 1}, "30": {MaxTileCol: 1<<30 - 1, MaxTileRow: 1<<30 - 1}, "regional": {MaxTileCol: 1, MaxTileRow: 1},
	}}
	layer := wmts.Layer{
		Title: "Survey", Styles: map[string]owscore.Style{"default": {Title: "Default"}}, DefaultStyle: "default",
		Formats: []string{vector}, MatrixSets: map[string]wmts.MatrixLink{"grid": link},
	}
	catalog := wmts.Catalog{
		Service:    owscore.Service{Title: "Tiles"},
		Layers:     map[string]wmts.Layer{"bounded": layer, "unbounded": layer},
		MatrixSets: map[string]wmts.MatrixSet{"grid": grid},
	}
	router, err := wmts.NewRouter([]wmts.Template{{
		Pattern:   "/tiles/{Layer}/{Style}/{TileMatrixSet}/{TileMatrix}/{TileRow}/{TileCol}.mvt",
		Operation: owscore.GetTile,
		Fixed:     map[string]string{"FORMAT": vector},
	}}, owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	options := wmts.CapabilitiesOptions{
		Endpoint: "https://example.test/wmts", PublicBaseURL: "https://example.test/a&b", Router: router,
	}
	metadata := wmts.CapabilitiesMetadata{
		WGS84Bounds: map[string][4]float64{"bounded": {-120, -20, 141, 65}},
		MatrixOrder: map[string][]string{"grid": ids},
	}
	for _, tc := range []struct {
		name     string
		encode   func() ([]byte, error)
		matrices []string
		limits   []string
		bounded  bool
	}{
		{"default", func() ([]byte, error) { return wmts.EncodeCapabilities(catalog, options) },
			[]string{"0", "1", "10", "2", "30", "regional"}, []string{"0", "10", "2", "30", "regional"}, false},
		{"catalog order", func() ([]byte, error) { return wmts.EncodeCapabilitiesWithMetadata(catalog, options, metadata) },
			ids, []string{"0", "2", "10", "30", "regional"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := tc.encode()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(data, []byte("/a&amp;b/tiles/")) {
				t.Fatalf("escaped resource URL missing: %s", data)
			}
			var doc struct {
				Layers []struct {
					Name string `xml:"Identifier"`
					Box  *struct {
						Lower string `xml:"LowerCorner"`
						Upper string `xml:"UpperCorner"`
					} `xml:"http://www.opengis.net/ows/1.1 WGS84BoundingBox"`
					Format   string   `xml:"Format"`
					Limits   []string `xml:"TileMatrixSetLink>TileMatrixSetLimits>TileMatrixLimits>TileMatrix"`
					Resource struct {
						Template string `xml:"template,attr"`
					} `xml:"ResourceURL"`
				} `xml:"Contents>Layer"`
				Matrices []struct {
					ID     string `xml:"Identifier"`
					Width  uint64 `xml:"TileWidth"`
					Height uint64 `xml:"TileHeight"`
				} `xml:"Contents>TileMatrixSet>TileMatrix"`
			}
			if err := xml.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			if len(doc.Layers) != 2 {
				t.Fatalf("layer count = %d", len(doc.Layers))
			}
			for _, got := range doc.Layers {
				if !slices.Equal(got.Limits, tc.limits) || got.Format != vector ||
					!strings.HasPrefix(got.Resource.Template, "https://example.test/a&b/tiles/") {
					t.Fatalf("layer %q: format=%q limits=%v URL=%q", got.Name, got.Format, got.Limits, got.Resource.Template)
				}
				if (got.Box != nil) != (tc.bounded && got.Name == "bounded") {
					t.Fatalf("unexpected bounds for layer %q: %+v", got.Name, got.Box)
				}
				if got.Box != nil && (got.Box.Lower != "-120 -20" || got.Box.Upper != "141 65") {
					t.Fatalf("corners must use longitude, latitude: %+v", got.Box)
				}
			}
			var matrixIDs []string
			for _, got := range doc.Matrices {
				matrixIDs = append(matrixIDs, got.ID)
				want := uint64(256)
				if got.ID == "1" {
					want = 512
				}
				if got.Width != want || got.Height != want {
					t.Fatalf("matrix %q: got %dx%d, want %dpx tiles", got.ID, got.Width, got.Height, want)
				}
			}
			if !slices.Equal(matrixIDs, tc.matrices) {
				t.Fatalf("matrix order %v, want %v", matrixIDs, tc.matrices)
			}
		})
	}
	r := wmts.TileRequest{Layer: "bounded", Style: "default", Format: vector, TileMatrixSet: "grid", TileMatrix: "30", TileCol: 1<<30 - 1, TileRow: 1<<30 - 1}
	if _, err := catalog.ValidateTile(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	r.TileCol++
	if _, err := catalog.ValidateTile(context.Background(), &r); err == nil || owscore.PublicError(err).Kind != owscore.TileOutOfRange {
		t.Fatalf("expected TileOutOfRange at next column: %v", err)
	}
}

func TestCapabilitiesRejectInvalidMetadata(t *testing.T) {
	_, catalog := demo.Catalogs()
	for _, tc := range []struct {
		name string
		data wmts.CapabilitiesMetadata
	}{
		{"nonfinite", wmts.CapabilitiesMetadata{WGS84Bounds: map[string][4]float64{"world": {math.NaN(), -90, 180, 90}}}},
		{"infinite", wmts.CapabilitiesMetadata{WGS84Bounds: map[string][4]float64{"world": {-180, math.Inf(-1), 180, 90}}}},
		{"latitude", wmts.CapabilitiesMetadata{WGS84Bounds: map[string][4]float64{"world": {-180, -91, 180, 90}}}},
		{"longitude", wmts.CapabilitiesMetadata{WGS84Bounds: map[string][4]float64{"world": {-180, -90, 181, 90}}}},
		{"reversed", wmts.CapabilitiesMetadata{WGS84Bounds: map[string][4]float64{"world": {1, -90, -1, 90}}}},
		{"unknown layer", wmts.CapabilitiesMetadata{WGS84Bounds: map[string][4]float64{"absent": {-180, -90, 180, 90}}}},
		{"unknown set", wmts.CapabilitiesMetadata{MatrixOrder: map[string][]string{"absent": {"0"}}}},
		{"unknown matrix", wmts.CapabilitiesMetadata{MatrixOrder: map[string][]string{"local": {"0", "absent"}}}},
		{"duplicate matrix", wmts.CapabilitiesMetadata{MatrixOrder: map[string][]string{"local": {"0", "0"}}}},
		{"incomplete order", wmts.CapabilitiesMetadata{MatrixOrder: map[string][]string{"local": {}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := wmts.EncodeCapabilitiesWithMetadata(catalog, wmts.CapabilitiesOptions{}, tc.data)
			if len(data) != 0 || err == nil {
				t.Fatalf("invalid metadata produced XML: %s", data)
			}
		})
	}
}
