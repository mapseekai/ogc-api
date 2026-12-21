package wmts_test

import (
	"encoding/xml"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wmts"
)

const googleScales = "http://www.opengis.net/def/wkss/OGC/1.0/GoogleMapsCompatible"

func TestWebMercatorGrid(t *testing.T) {
	for _, size := range []int{256, 512} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			set, ids, err := wmts.NewWebMercator(wmts.WebMercatorOptions{MaxZoom: 24, TileSize: size})
			if err != nil || len(ids) != 25 || len(set.Matrices) != 25 || set.CRS != "urn:ogc:def:crs:EPSG::3857" {
				t.Fatal(ids, set.CRS, err)
			}
			if (size == 256 && set.WellKnownScaleSet != googleScales) || (size == 512 && set.WellKnownScaleSet != "") {
				t.Fatal(set.WellKnownScaleSet)
			}
			// Reference values from OGC 17-083r4, tables C.4 and D.1.
			for _, tc := range []struct {
				id    string
				n     uint64
				scale float64
			}{
				{"0", 1, 559082264.0287178}, {"2", 4, 139770566.0071794}, {"24", 16777216, 33.32389974765287},
			} {
				m := set.Matrices[tc.id]
				if m.TileWidth != uint64(size) || m.TileHeight != uint64(size) || m.MatrixWidth != tc.n || m.MatrixHeight != tc.n {
					t.Fatalf("%s: %+v", tc.id, m)
				}
				scale := tc.scale * 256 / float64(size)
				if math.Abs(m.ScaleDenominator-scale) > 1e-12*scale {
					t.Fatal(m)
				}
				half := 20037508.342789244
				width := float64(m.TileWidth*m.MatrixWidth) * m.ScaleDenominator * 0.00028
				if math.Abs(m.TopLeftCorner[0]+half) > 1e-7 || math.Abs(m.TopLeftCorner[1]-half) > 1e-7 || math.Abs(width-2*half) > 1e-7 {
					t.Fatal(m, width)
				}
			}
		})
	}
}

func TestWebMercatorPublication(t *testing.T) {
	set, ids, err := wmts.NewWebMercator(wmts.WebMercatorOptions{MinZoom: 2, MaxZoom: 10, TileSize: 256})
	if err != nil || !slices.Equal(ids, []string{"2", "3", "4", "5", "6", "7", "8", "9", "10"}) {
		t.Fatal(ids, err)
	}
	_, catalog := demo.Catalogs()
	catalog.MatrixSets["local"] = set
	catalog.Layers["world"].MatrixSets["local"] = wmts.MatrixLink{Limits: map[string]wmts.MatrixLimits{
		"2":  {MaxTileRow: 3, MaxTileCol: 3},
		"10": {MaxTileRow: 1023, MaxTileCol: 1023},
	}}
	metadata := wmts.CapabilitiesMetadata{MatrixOrder: map[string][]string{"local": ids}}
	data, err := wmts.EncodeCapabilitiesWithMetadata(catalog, wmts.CapabilitiesOptions{Endpoint: "https://example.test/wmts"}, metadata)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		IDs    []string `xml:"Contents>TileMatrixSet>TileMatrix>Identifier"`
		Limits []string `xml:"Contents>Layer>TileMatrixSetLink>TileMatrixSetLimits>TileMatrixLimits>TileMatrix"`
		Scales string   `xml:"Contents>TileMatrixSet>WellKnownScaleSet"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil || !slices.Equal(doc.IDs, ids) || !slices.Equal(doc.Limits, []string{"2", "10"}) || doc.Scales != googleScales {
		t.Fatal(doc, err)
	}
	r, err := wmts.Parse("SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetTile&LAYER=world&STYLE=default&FORMAT=image/png&TILEMATRIXSET=local&TILEMATRIX=2&TILEROW=3&TILECOL=3", owscore.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.ValidateTile(t.Context(), r.Tile); err != nil {
		t.Fatal(err)
	}
	r.Tile.TileCol = 4
	if _, err := catalog.ValidateTile(t.Context(), r.Tile); err == nil || owscore.PublicError(err).Kind != owscore.TileOutOfRange {
		t.Fatal(err)
	}
}

func TestWebMercatorOptions(t *testing.T) {
	for _, o := range []wmts.WebMercatorOptions{
		{}, {TileSize: -1}, {TileSize: 257}, {MinZoom: -1, TileSize: 256}, {MinZoom: 3, MaxZoom: 2, TileSize: 256},
		{MaxZoom: math.MaxInt, TileSize: 256}, {MaxZoom: 56, TileSize: 256}, {MaxZoom: 55, TileSize: 512},
		{TileSize: 256, MatrixIDs: []string{}}, {TileSize: 256, MatrixIDs: []string{" "}},
		{TileSize: 256, MatrixIDs: []string{"x\x00"}}, {TileSize: 256, MaxZoom: 1, MatrixIDs: []string{"x", "x"}},
	} {
		if set, order, err := wmts.NewWebMercator(o); err == nil || set.Matrices != nil || order != nil {
			t.Fatalf("accepted %+v", o)
		}
	}
	names := []string{"z25", "z26"}
	set, ids, err := wmts.NewWebMercator(wmts.WebMercatorOptions{MinZoom: 25, MaxZoom: 26, TileSize: 256, MatrixIDs: names})
	names[0] = "other"
	if err != nil || !slices.Equal(ids, []string{"z25", "z26"}) || set.Matrices["z25"].MatrixHeight != 1<<25 || set.WellKnownScaleSet != "" {
		t.Fatal(set, ids, err)
	}
}

func TestWebMercatorMaxZoom(t *testing.T) {
	for _, tc := range []struct{ size, zoom int }{{256, 55}, {512, 54}} {
		t.Run(fmt.Sprint(tc.size), func(t *testing.T) {
			set, ids, err := wmts.NewWebMercator(wmts.WebMercatorOptions{MinZoom: tc.zoom, MaxZoom: tc.zoom, TileSize: tc.size})
			if err != nil || len(ids) != 1 || len(set.Matrices) != 1 || set.WellKnownScaleSet != "" {
				t.Fatal(set, ids, err)
			}
			m := set.Matrices[ids[0]]
			if m.MatrixWidth*m.TileWidth != 1<<63 || m.ScaleDenominator <= 0 || math.IsInf(m.ScaleDenominator, 0) {
				t.Fatal(m)
			}
		})
	}
}

func ExampleNewWebMercator() {
	set, ids, err := wmts.NewWebMercator(wmts.WebMercatorOptions{MinZoom: 2, MaxZoom: 4, TileSize: 256})
	if err != nil {
		fmt.Println(err)
		return
	}
	catalog := wmts.Catalog{MatrixSets: map[string]wmts.MatrixSet{"world": set}}
	metadata := wmts.CapabilitiesMetadata{MatrixOrder: map[string][]string{"world": ids}}
	fmt.Println(metadata.MatrixOrder["world"], catalog.MatrixSets["world"].Matrices["2"].MatrixWidth)
	// Output: [2 3 4] 4
}

func BenchmarkNewWebMercator(b *testing.B) {
	for b.Loop() {
		set, ids, err := wmts.NewWebMercator(wmts.WebMercatorOptions{MaxZoom: 24, TileSize: 256})
		if err != nil || len(ids) != 25 || set.Matrices["24"].MatrixHeight != 1<<24 {
			b.Fatal(ids, err)
		}
	}
}
