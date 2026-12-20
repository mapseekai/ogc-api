package wcs

import (
	"strconv"

	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

const (
	namespace = "http://www.opengis.net/wcs"
	schemaURL = "https://schemas.opengis.net/wcs/1.0.0/"
	crs84     = "urn:ogc:def:crs:OGC:1.3:CRS84"
)

func (s *Service) capabilities(params kvp.Params) ([]byte, error) {
	r := kvp.Reader{Params: params}
	section := r.String("SECTION", false, true)
	r.String("UPDATESEQUENCE", false, true)
	if r.Err != nil {
		return nil, r.Err
	}
	root := "WCS_Capabilities"
	var sections []string
	switch section {
	case "", "/", "/WCS_Capabilities":
		sections = []string{"Service", "Capability", "ContentMetadata"}
	case "/WCS_Capabilities/Service", "/WCS_Capabilities/Capability", "/WCS_Capabilities/ContentMetadata":
		root = section[len("/WCS_Capabilities/"):]
		sections = []string{root}
	default:
		return nil, owscore.Invalid("SECTION")
	}
	w := xmlutil.New(s.config.Limits.MaxCapabilitiesBytes)
	startDocument(w, root, "wcsCapabilities.xsd")
	for _, element := range sections {
		if root != element {
			w.Start(element)
		}
		switch element {
		case "Service":
			writeService(w, s.config.Service)
		case "Capability":
			writeOperations(w, s.config.Endpoint)
		case "ContentMetadata":
			for _, coverage := range s.config.Coverages {
				w.Start("CoverageOfferingBrief")
				writeBrief(w, coverage)
				w.End()
			}
		}
		if root != element {
			w.End()
		}
	}
	w.End()
	return w.Bytes()
}

func (s *Service) describe(params kvp.Params) ([]byte, error) {
	ids, present, err := params.ListLimit("COVERAGE", s.config.Limits.MaxLayers)
	if err != nil {
		return nil, err
	}
	coverages := s.config.Coverages
	if present {
		if len(ids) == 0 {
			return nil, owscore.Invalid("COVERAGE")
		}
		coverages = make([]Coverage, 0, len(ids))
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if id == "" || seen[id] {
				return nil, owscore.Invalid("COVERAGE")
			}
			index, ok := s.byID[id]
			if !ok {
				return nil, coverageUnavailable()
			}
			seen[id] = true
			coverages = append(coverages, s.config.Coverages[index])
		}
	}
	w := xmlutil.New(s.config.Limits.MaxCapabilitiesBytes)
	startDocument(w, "CoverageDescription", "describeCoverage.xsd")
	for _, coverage := range coverages {
		writeCoverage(w, coverage)
	}
	w.End()
	return w.Bytes()
}

func startDocument(w *xmlutil.Writer, element, schema string) {
	w.Start(element,
		xmlutil.A("xmlns", namespace),
		xmlutil.A("xmlns:gml", "http://www.opengis.net/gml"),
		xmlutil.A("xmlns:xlink", "http://www.w3.org/1999/xlink"),
		xmlutil.A("xmlns:xsi", "http://www.w3.org/2001/XMLSchema-instance"),
		xmlutil.A("xsi:schemaLocation", namespace+" "+schemaURL+schema),
		xmlutil.A("version", Version),
	)
}

func writeService(w *xmlutil.Writer, service owscore.Service) {
	w.Optional("description", service.Abstract)
	w.Element("name", "WCS")
	w.Element("label", valueOr(service.Title, "Web Coverage Service"))
	if len(service.Keywords) != 0 {
		w.Start("keywords")
		for _, keyword := range service.Keywords {
			w.Element("keyword", keyword)
		}
		w.End()
	}
	w.Element("fees", valueOr(service.Fees, "NONE"))
	w.Element("accessConstraints", valueOr(service.AccessConstraints, "NONE"))
}

func writeOperations(w *xmlutil.Writer, endpoint string) {
	w.Start("Request")
	for _, operation := range []string{getCapabilities, describeCoverage, getCoverage} {
		w.Start(operation)
		w.Start("DCPType")
		w.Start("HTTP")
		w.Start("Get")
		w.Element("OnlineResource", "", xmlutil.A("xlink:type", "simple"), xmlutil.A("xlink:href", endpoint))
		w.End()
		w.End()
		w.End()
		w.End()
	}
	w.End()
	w.Start("Exception")
	w.Element("Format", ExceptionMediaType)
	w.End()
}

func writeCoverage(w *xmlutil.Writer, c Coverage) {
	w.Start("CoverageOffering")
	writeBrief(w, c)
	w.Start("domainSet")
	w.Start("spatialDomain")
	w.Start("gml:Envelope", xmlutil.A("srsName", c.NativeCRS))
	writeCorners(w, c.NativeGrid.Bounds)
	w.End()
	writeGrid(w, c.NativeCRS, c.NativeGrid)
	w.End()
	w.End()
	w.Start("rangeSet")
	w.Start("RangeSet")
	w.Element("name", valueOr(c.Range.Name, "values"))
	w.Element("label", valueOr(c.Range.Title, "Coverage values"))
	if c.Range.NoData != "" {
		w.Start("nullValues")
		w.Element("singleValue", c.Range.NoData)
		w.End()
	}
	w.End()
	w.End()
	w.Start("supportedCRSs")
	w.Element("requestResponseCRSs", c.NativeCRS)
	w.Element("nativeCRSs", c.NativeCRS)
	w.End()
	var attrs []xmlutil.Attr
	if c.NativeFormat != "" {
		attrs = append(attrs, xmlutil.A("nativeFormat", c.NativeFormat))
	}
	w.Start("supportedFormats", attrs...)
	for _, format := range c.Formats {
		w.Element("formats", format.Name)
	}
	w.End()
	w.Start("supportedInterpolations", xmlutil.A("default", nearestNeighbor))
	w.Element("interpolationMethod", nearestNeighbor)
	w.End()
	w.End()
}

func writeBrief(w *xmlutil.Writer, c Coverage) {
	w.Optional("description", c.Description)
	w.Element("name", c.ID)
	w.Element("label", valueOr(c.Title, c.ID))
	w.Start("lonLatEnvelope", xmlutil.A("srsName", crs84))
	writeCorners(w, c.WGS84Bounds)
	w.End()
}

func writeGrid(w *xmlutil.Writer, crs string, grid Grid) {
	dx, dy := grid.resX(), grid.resY()
	w.Start("gml:RectifiedGrid", xmlutil.A("srsName", crs), xmlutil.A("dimension", "2"))
	w.Start("gml:limits")
	w.Start("gml:GridEnvelope")
	w.Element("gml:low", "0 0")
	w.Element("gml:high", strconv.FormatUint(grid.Width-1, 10)+" "+strconv.FormatUint(grid.Height-1, 10))
	w.End()
	w.End()
	w.Element("gml:axisName", "x")
	w.Element("gml:axisName", "y")
	w.Start("gml:origin")
	w.Element("gml:pos", pair(grid.Bounds.MinX+dx/2, grid.Bounds.MaxY-dy/2))
	w.End()
	w.Element("gml:offsetVector", pair(dx, 0))
	w.Element("gml:offsetVector", pair(0, -dy))
	w.End()
}

func writeCorners(w *xmlutil.Writer, bounds Bounds) {
	w.Element("gml:pos", pair(bounds.MinX, bounds.MinY))
	w.Element("gml:pos", pair(bounds.MaxX, bounds.MaxY))
}

func pair(x, y float64) string {
	return strconv.FormatFloat(x, 'g', -1, 64) + " " + strconv.FormatFloat(y, 'g', -1, 64)
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
