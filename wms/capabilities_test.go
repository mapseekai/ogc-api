package wms_test

import (
	"encoding/xml"
	"slices"
	"testing"

	"github.com/mapseekai/ogc-api/examples/demo"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/wms"
)

func TestCapabilitiesFragment(t *testing.T) {
	c, _ := demo.Catalogs()
	for _, version := range wms.Versions() {
		t.Run(version, func(t *testing.T) {
			const base = "https://example.test/wms"
			for _, suffix := range []string{"#", "#part", "%23"} {
				for _, field := range []string{"default", "online", "map"} {
					options := wms.CapabilitiesOptions{Version: version, Endpoint: base}
					var metadata wms.CapabilitiesMetadata
					switch field {
					case "default":
						options.Endpoint += suffix
					case "online":
						metadata.OnlineResource = base + suffix
					case "map":
						metadata.OperationEndpoints = map[owscore.Operation]string{owscore.GetMap: base + suffix}
					}
					if _, err := wms.EncodeCapabilitiesWithMetadata(c, options, metadata); (err == nil) != (suffix == "%23") {
						t.Errorf("%s %q: %v", field, suffix, err)
					}
				}
			}
		})
	}
}

func TestCapabilitiesExtents(t *testing.T) {
	c := wms.Catalog{Service: owscore.Service{Title: "Survey"}, Formats: []string{"image/png"}, Layers: map[string]wms.Layer{
		"a": {Title: "A", CRS: []string{"EPSG:4326", "EPSG:3857"}, GeographicBounds: [4]float64{10, 20, 30, 40}, BoundingBoxes: map[string][4]float64{"EPSG:3857": {1, 2, 3, 4}}},
		"b": {Title: "B", CRS: []string{"EPSG:4326"}, GeographicBounds: [4]float64{-10, -20, 20, 30}},
	}}
	for _, version := range []string{"1.1.1", "1.3.0"} {
		t.Run(version, func(t *testing.T) {
			data, err := wms.EncodeCapabilities(c, wms.CapabilitiesOptions{Version: version, Endpoint: "https://example.invalid/wms"})
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Layer struct {
					SRS []string `xml:"SRS"`
					CRS []string `xml:"CRS"`
					Box struct {
						MinX float64 `xml:"minx,attr"`
						MinY float64 `xml:"miny,attr"`
						MaxX float64 `xml:"maxx,attr"`
						MaxY float64 `xml:"maxy,attr"`
					} `xml:"LatLonBoundingBox"`
					Children []struct {
						Boxes []struct {
							CRS  string  `xml:"CRS,attr"`
							SRS  string  `xml:"SRS,attr"`
							MinX float64 `xml:"minx,attr"`
							MinY float64 `xml:"miny,attr"`
							MaxX float64 `xml:"maxx,attr"`
							MaxY float64 `xml:"maxy,attr"`
						} `xml:"BoundingBox"`
					} `xml:"Layer"`
				} `xml:"Capability>Layer"`
			}
			if err := xml.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			root := doc.Layer
			box := root.Children[0].Boxes[0]
			if version == "1.3.0" {
				if len(root.CRS) != 1 || root.CRS[0] != "EPSG:4326" || box.CRS != "EPSG:4326" || box.MinX != 20 || box.MinY != 10 || box.MaxX != 40 || box.MaxY != 30 {
					t.Fatalf("axis order or inherited CRS: %s", data)
				}
			} else if len(root.SRS) != 1 || root.Box.MinX != -10 || root.Box.MinY != -20 || root.Box.MaxX != 30 || root.Box.MaxY != 40 || box.MinX != 10 || box.MinY != 20 {
				t.Fatalf("root union bounds or CRS: %s", data)
			}
			projected := root.Children[0].Boxes[1]
			if projected.MinX != 1 || projected.MinY != 2 || projected.MaxX != 3 || projected.MaxY != 4 {
				t.Fatalf("projected extent changed: %s", data)
			}
		})
	}
}

func TestNamedRootCapabilities(t *testing.T) {
	const serviceURL = "https://example.test/contact?a=1&b=2"
	const capsURL = "https://example.test/wms/capabilities"
	const mapURL = "https://example.test/wms/render?a=1&b=2"
	const infoURL = "https://example.test/wms/query"
	metadata := wms.CapabilitiesMetadata{
		NamedRootLayer: true, OnlineResource: serviceURL,
		OperationEndpoints: map[owscore.Operation]string{
			owscore.GetCapabilities: capsURL, owscore.GetMap: mapURL, owscore.GetFeatureInfo: infoURL,
		},
	}
	for _, tc := range []struct {
		name, version             string
		queryable, handler, multi bool
	}{
		{"queryable", "1.3.0", true, true, false},
		{"not queryable", "1.3.0", false, true, false},
		{"no handler", "1.3.0", true, false, false},
		{"older version", "1.1.1", true, true, false},
		{"multiple layers", "1.3.0", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := wms.Catalog{
				Service: owscore.Service{Title: "Survey"},
				Formats: []string{"image/png", "image/jpeg"}, InfoFormats: []string{"application/json", "text/plain"},
				Layers: map[string]wms.Layer{
					"roads": {
						Title: "Road survey", CRS: []string{"EPSG:4326", "CRS:84"}, GeographicBounds: [4]float64{10, -20, 30, 40},
						Styles: map[string]owscore.Style{"day": {Title: "Daytime"}}, Queryable: tc.queryable,
					},
				},
			}
			if tc.multi {
				c.Layers["paths"] = c.Layers["roads"]
			}
			data, err := wms.EncodeCapabilitiesWithMetadata(c, wms.CapabilitiesOptions{
				Version: tc.version, Endpoint: "https://example.test/wms", FeatureInfo: tc.handler,
				Limits: owscore.Limits{MaxLayers: 1, MaxImageWidth: 4096, MaxImageHeight: 2048},
			}, metadata)
			if err != nil {
				t.Fatal(err)
			}
			type operation struct {
				Formats []string `xml:"Format"`
				Link    struct {
					URL string `xml:"http://www.w3.org/1999/xlink href,attr"`
				} `xml:"DCPType>HTTP>Get>OnlineResource"`
			}
			var doc struct {
				Service struct {
					Resource struct {
						URL string `xml:"http://www.w3.org/1999/xlink href,attr"`
					} `xml:"OnlineResource"`
					Limit  int `xml:"LayerLimit"`
					Width  int `xml:"MaxWidth"`
					Height int `xml:"MaxHeight"`
				}
				Capabilities operation  `xml:"Capability>Request>GetCapabilities"`
				Map          operation  `xml:"Capability>Request>GetMap"`
				Info         *operation `xml:"Capability>Request>GetFeatureInfo"`
				Root         struct {
					Name      string   `xml:"Name"`
					Title     string   `xml:"Title"`
					Queryable string   `xml:"queryable,attr"`
					CRS       []string `xml:"CRS"`
					Styles    []string `xml:"Style>Name"`
					West      float64  `xml:"EX_GeographicBoundingBox>westBoundLongitude"`
					South     float64  `xml:"EX_GeographicBoundingBox>southBoundLatitude"`
					East      float64  `xml:"EX_GeographicBoundingBox>eastBoundLongitude"`
					North     float64  `xml:"EX_GeographicBoundingBox>northBoundLatitude"`
					Children  []struct {
						Name string `xml:"Name"`
					} `xml:"Layer"`
				} `xml:"Capability>Layer"`
			}
			if err := xml.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			if doc.Service.Resource.URL != serviceURL || doc.Map.Link.URL != mapURL+"&" ||
				doc.Capabilities.Link.URL != capsURL+"?" || !slices.Equal(doc.Map.Formats, c.Formats) {
				t.Fatalf("publication URLs or formats differ: %s", data)
			}
			if tc.version == "1.3.0" && (doc.Service.Limit != 1 || doc.Service.Width != 4096 || doc.Service.Height != 2048) {
				t.Fatalf("service limits: %+v", doc.Service)
			}
			if tc.multi || tc.version != "1.3.0" {
				if doc.Root.Name != "" || len(doc.Root.Children) != len(c.Layers) {
					t.Fatalf("legacy layer structure changed: %s", data)
				}
				return
			}
			wantQueryable := "0"
			if tc.queryable && tc.handler {
				wantQueryable = "1"
			}
			r := doc.Root
			if r.Name != "roads" || r.Title != "Road survey" || len(r.Children) != 0 || r.Queryable != wantQueryable ||
				!slices.Equal(r.CRS, []string{"EPSG:4326", "CRS:84"}) || !slices.Equal(r.Styles, []string{"day"}) ||
				r.West != 10 || r.South != -20 || r.East != 30 || r.North != 40 {
				t.Fatalf("named layer metadata: %+v", r)
			}
			if (doc.Info != nil) != (wantQueryable == "1") ||
				doc.Info != nil && (doc.Info.Link.URL != infoURL+"?" || !slices.Equal(doc.Info.Formats, c.InfoFormats)) {
				t.Fatalf("GetFeatureInfo declaration disagrees with layer capability: %+v", doc.Info)
			}
		})
	}
}
