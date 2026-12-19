package wcs_test

import (
	"encoding/xml"
	"net/http"
	"reflect"
	"testing"

	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/wcs"
)

const (
	wcsNamespace  = "http://www.opengis.net/wcs"
	getCapsQuery  = "SERVICE=WCS&REQUEST=GetCapabilities"
	describeQuery = "SERVICE=WCS&REQUEST=DescribeCoverage&VERSION=1.0.0"
)

func TestCapabilitiesMetadata(t *testing.T) {
	cfg := testConfig(unexpectedRead(t))
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Coverages[0].Title = "mutated title"
	cfg.Service.Keywords[0] = "mutated keyword"
	plan := s.Handle(t.Context(), http.MethodGet, "service=wcs&request=getcapabilities&VERSION=2.0.1&project_uid=public")
	var doc struct {
		XMLName xml.Name `xml:"http://www.opengis.net/wcs WCS_Capabilities"`
		Version string   `xml:"version,attr"`
		Title   string   `xml:"Service>label"`
		Keyword string   `xml:"Service>keywords>keyword"`
		Request struct {
			Operations []struct {
				XMLName xml.Name
				Get     struct {
					URL string `xml:"http://www.w3.org/1999/xlink href,attr"`
				} `xml:"DCPType>HTTP>Get>OnlineResource"`
				Post *struct{} `xml:"DCPType>HTTP>Post"`
			} `xml:",any"`
		} `xml:"Capability>Request"`
		Exception string `xml:"Capability>Exception>Format"`
		Coverage  struct {
			ID       string `xml:"name"`
			Label    string `xml:"label"`
			Envelope struct {
				CRS     string   `xml:"srsName,attr"`
				Corners []string `xml:"http://www.opengis.net/gml pos"`
			} `xml:"lonLatEnvelope"`
		} `xml:"ContentMetadata>CoverageOfferingBrief"`
	}
	readMetadata(t, plan, &doc)
	if doc.Version != "1.0.0" || doc.Title != "Samples & elevation" || doc.Keyword != "terrain" || doc.Exception != "application/vnd.ogc.se_xml" {
		t.Fatalf("incorrect capabilities metadata: %+v", doc)
	}
	var names []string
	for _, op := range doc.Request.Operations {
		if op.XMLName.Space != wcsNamespace || op.Get.URL != "https://maps.example/wcs?scope=public&tag=a%26b&" || op.Post != nil {
			t.Fatalf("incorrect operation binding: %+v", op)
		}
		names = append(names, op.XMLName.Local)
	}
	if !reflect.DeepEqual(names, []string{"GetCapabilities", "DescribeCoverage", "GetCoverage"}) {
		t.Fatalf("operations = %v", names)
	}
	if doc.Coverage.ID != "elevation" || doc.Coverage.Label != "Elevation <survey>" || doc.Coverage.Envelope.CRS != "urn:ogc:def:crs:OGC:1.3:CRS84" || !reflect.DeepEqual(doc.Coverage.Envelope.Corners, []string{"150 -43", "154 -41"}) {
		t.Fatalf("incorrect published coverage: %+v", doc.Coverage)
	}
}

func TestCapabilitiesSections(t *testing.T) {
	s := newService(t, unexpectedRead(t))
	for _, tc := range []struct{ section, root string }{
		{"/", "WCS_Capabilities"},
		{"/WCS_Capabilities", "WCS_Capabilities"},
		{"/WCS_Capabilities/Service", "Service"},
		{"/WCS_Capabilities/Capability", "Capability"},
		{"/WCS_Capabilities/ContentMetadata", "ContentMetadata"},
	} {
		t.Run(tc.root, func(t *testing.T) {
			var doc struct {
				XMLName xml.Name
				Version string `xml:"version,attr"`
			}
			readMetadata(t, s.Handle(t.Context(), http.MethodGet, getCapsQuery+"&SECTION="+tc.section), &doc)
			if doc.XMLName.Local != tc.root || doc.XMLName.Space != wcsNamespace || doc.Version != "1.0.0" {
				t.Fatalf("section document = %+v", doc)
			}
		})
	}
	checkException(t, s.Handle(t.Context(), http.MethodGet, getCapsQuery+"&SECTION=/WCS_Capabilities/Unlisted"), 400, "InvalidParameterValue", "SECTION")
}

func TestDescribeCoverageMatchesNativeGridAndFormats(t *testing.T) {
	cfg := testConfig(unexpectedRead(t))
	cfg.Coverages[0].NativeFormat = "TIFF"
	cfg.Coverages[0].Formats = append(cfg.Coverages[0].Formats, wcs.Format{Name: "NetCDF", MediaType: "application/x-netcdf"})
	projected := cfg.Coverages[0]
	projected.ID = "elevation,projected"
	projected.NativeCRS = "EPSG:3857"
	projected.NativeGrid = wcs.Grid{Bounds: wcs.Bounds{MinX: 1000, MinY: -4000, MaxX: 1400, MaxY: -3600}, Width: 8, Height: 4}
	cfg.Coverages = append(cfg.Coverages, projected)
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Coverages[0].Formats[0] = wcs.Format{Name: "mutated", MediaType: "image/png"}
	for _, tc := range []struct {
		query string
		ids   []string
	}{
		{describeQuery, []string{"elevation", "elevation,projected"}},
		{describeQuery + "&COVERAGE=elevation%2Cprojected,elevation", []string{"elevation,projected", "elevation"}},
	} {
		var doc struct {
			XMLName   xml.Name `xml:"http://www.opengis.net/wcs CoverageDescription"`
			Version   string   `xml:"version,attr"`
			Coverages []struct {
				ID       string `xml:"name"`
				Envelope struct {
					CRS     string   `xml:"srsName,attr"`
					Corners []string `xml:"http://www.opengis.net/gml pos"`
				} `xml:"domainSet>spatialDomain>Envelope"`
				Grid struct {
					XMLName xml.Name `xml:"http://www.opengis.net/gml RectifiedGrid"`
					CRS     string   `xml:"srsName,attr"`
					High    string   `xml:"limits>GridEnvelope>high"`
					Origin  string   `xml:"origin>pos"`
					Offsets []string `xml:"http://www.opengis.net/gml offsetVector"`
				} `xml:"domainSet>spatialDomain>RectifiedGrid"`
				CRS       string `xml:"supportedCRSs>nativeCRSs"`
				ClientCRS string `xml:"supportedCRSs>requestResponseCRSs"`
				RangeName string `xml:"rangeSet>RangeSet>name"`
				NoData    string `xml:"rangeSet>RangeSet>nullValues>singleValue"`
				Format    struct {
					Native    string   `xml:"nativeFormat,attr"`
					Supported []string `xml:"formats"`
				} `xml:"supportedFormats"`
				Interpolation string `xml:"supportedInterpolations>interpolationMethod"`
			} `xml:"CoverageOffering"`
		}
		readMetadata(t, s.Handle(t.Context(), http.MethodGet, tc.query), &doc)
		if doc.Version != "1.0.0" || len(doc.Coverages) != len(tc.ids) {
			t.Fatalf("unexpected descriptions: %+v", doc)
		}
		for i, c := range doc.Coverages {
			if c.ID != tc.ids[i] || c.NoData != "-9999" || c.RangeName != "height" || c.Format.Native != "TIFF" || c.Interpolation != "nearest neighbor" || !reflect.DeepEqual(c.Format.Supported, []string{"GeoTIFF", "NetCDF"}) {
				t.Fatalf("incorrect coverage range and formats: %+v", c)
			}
			wantCRS, high, origin := "EPSG:4326", "3 1", "150.5 -41.5"
			corners, offsets := []string{"150 -43", "154 -41"}, []string{"1 0", "0 -1"}
			if c.ID == projected.ID {
				wantCRS, high, origin = "EPSG:3857", "7 3", "1025 -3650"
				corners, offsets = []string{"1000 -4000", "1400 -3600"}, []string{"50 0", "0 -100"}
			}
			if c.CRS != wantCRS || c.ClientCRS != wantCRS || c.Envelope.CRS != wantCRS || c.Grid.CRS != wantCRS || c.Grid.High != high || c.Grid.Origin != origin || !reflect.DeepEqual(c.Envelope.Corners, corners) || !reflect.DeepEqual(c.Grid.Offsets, offsets) {
				t.Fatalf("incorrect native grid for %q: %+v %+v", c.ID, c.Envelope, c.Grid)
			}
		}
	}
	checkException(t, s.Handle(t.Context(), http.MethodGet, describeQuery+"&COVERAGE=hidden"), 404, "CoverageNotDefined", "COVERAGE")
}

func TestMetadataLimitReturnsException(t *testing.T) {
	cfg := testConfig(unexpectedRead(t))
	cfg.Limits.MaxCapabilitiesBytes = 40
	s, err := wcs.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{getCapsQuery, describeQuery} {
		checkException(t, s.Handle(t.Context(), http.MethodGet, query), 500, "NoApplicableCode", "")
	}
}

func readMetadata(t testing.TB, plan *response.Plan, destination any) {
	t.Helper()
	data := readPlan(t, plan)
	if plan.Status != 200 || plan.Headers["Content-Type"] != "application/xml" {
		t.Fatalf("metadata plan = %d %v %s", plan.Status, plan.Headers, data)
	}
	if err := xml.Unmarshal(data, destination); err != nil {
		t.Fatal(err)
	}
}
