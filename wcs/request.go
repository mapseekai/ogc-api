package wcs

import (
	"math"
	"strconv"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
)

const (
	getCapabilities  = "GetCapabilities"
	describeCoverage = "DescribeCoverage"
	getCoverage      = "GetCoverage"
	nearestNeighbor  = "nearest neighbor"
)

// Stable causes of coverage window errors, accessible via errors.Is.
const (
	BBoxFormat       ParameterReason = "invalid bbox format"
	BBoxRange        ParameterReason = "invalid bbox range"
	BBoxIntersection ParameterReason = "no bbox intersection"
	SizeConflict     ParameterReason = "conflicting size modes"
	SizeFormat       ParameterReason = "invalid image dimension"
	Resolution       ParameterReason = "invalid resolution"
	InvalidGrid      ParameterReason = "invalid output grid"
	PixelLimit       ParameterReason = "grid size or pixel limit"
)

// ParameterReason classifies parameter errors without exposing client data.
type ParameterReason string

// Error returns a diagnostic description independent of the exception text.
func (reason ParameterReason) Error() string { return string(reason) }

func parameterError(err error, reason ParameterReason) error {
	e := owscore.PublicError(err)
	e.Cause = reason
	return e
}

func (p ParsePolicy) parseOperation(params kvp.Params) (string, error) {
	r := kvp.Reader{Params: params}
	service := r.String("SERVICE", true, false)
	if !strings.EqualFold(service, "WCS") {
		r.SetError(owscore.Invalid("SERVICE"))
	}
	request := r.String("REQUEST", true, false)
	var operation string
	switch kvp.Key(request) {
	case "GETCAPABILITIES":
		operation = getCapabilities
	case "DESCRIBECOVERAGE":
		operation = describeCoverage
	case "GETCOVERAGE":
		operation = getCoverage
	default:
		r.SetError(owscore.Fail(owscore.UnsupportedOperation, "REQUEST", "Unsupported WCS operation"))
	}
	if p.ParametersBeforeVersion {
		r.SetError(p.checkAllowed(operation, params))
	}
	capabilities := operation == getCapabilities
	version := r.String("VERSION", !capabilities, capabilities)
	if capabilities && version != "" {
		_, err := owscore.ParseVersion(version)
		r.SetError(err)
	}
	if !capabilities && version != Version {
		r.SetError(owscore.Invalid("VERSION"))
	}
	if !p.ParametersBeforeVersion {
		r.SetError(p.checkAllowed(operation, params))
	}
	return operation, r.Err
}

// Without metadata only intrinsic syntax, size and grid constraints apply.
// The caller passes a local copy. Preserve the original bounds as well as the
// rounded output grid so padding cannot make a disjoint request intersect.
func (req *ParsedRequest) window(limits owscore.Limits, c *Coverage) (Window, error) {
	params := req.params
	r := kvp.Reader{Params: params}
	if crs := r.String("CRS", true, false); c != nil && crs != c.NativeCRS {
		r.SetError(owscore.Invalid("CRS"))
	}
	if crs := r.String("RESPONSE_CRS", false, false); c != nil && crs != "" && crs != c.NativeCRS {
		r.SetError(owscore.Invalid("RESPONSE_CRS"))
	}
	name := r.String("FORMAT", true, false)
	var format Format
	if c != nil {
		var ok bool
		format, ok = outputFormat(c.Formats, name)
		if !ok {
			r.SetError(owscore.Fail(owscore.InvalidFormat, "FORMAT", "The requested coverage format is unavailable"))
		}
	}
	if r.Err != nil {
		return Window{}, r.Err
	}
	if req.grid.Height == 0 {
		bounds, err := parseExtent(params)
		if err != nil {
			return Window{}, err
		}
		req.bounds = bounds
	}
	if c != nil && !req.bounds.overlaps(c.NativeGrid.Bounds) {
		return Window{}, extentError(BBoxIntersection)
	}
	lonLat := c != nil && geographic(c.NativeCRS)
	if lonLat && !req.bounds.withinWGS84() {
		return Window{}, parameterError(owscore.Fail(owscore.InvalidParameter, "BBOX", "BBOX is outside longitude/latitude limits"), BBoxRange)
	}
	if req.grid.Height == 0 {
		grid, err := outputGrid(params, req.bounds)
		if err != nil {
			return Window{}, err
		}
		req.grid = grid
	}
	grid := req.grid
	budgetField := "WIDTH"
	if params.Has("RESX") {
		budgetField = "RESX"
	}
	if grid.Width > limits.MaxImageWidth || grid.Height > limits.MaxImageHeight || grid.Width > limits.MaxImagePixels/grid.Height {
		return Window{}, parameterError(owscore.Fail(owscore.InvalidParameter, budgetField, "Requested grid exceeds the configured size or pixel limit"), PixelLimit)
	}
	if !grid.valid() {
		return Window{}, parameterError(owscore.Fail(owscore.InvalidParameter, budgetField, "Request produces an invalid grid"), InvalidGrid)
	}
	if lonLat && !grid.Bounds.withinWGS84() {
		field := "RESX"
		if grid.Bounds.MaxX <= 180 {
			field = "RESY"
		}
		return Window{}, parameterError(owscore.Fail(owscore.InvalidParameter, field, "Resolution extends the grid outside longitude/latitude limits"), Resolution)
	}
	if c == nil {
		return Window{Grid: grid}, nil
	}
	return Window{CoverageID: c.ID, CRS: c.NativeCRS, Grid: grid, Format: format}, nil
}

func outputGrid(params kvp.Params, bounds Bounds) (Grid, error) {
	r := kvp.Reader{Params: params}
	grid := Grid{Bounds: bounds}

	if params.Has("RESX") || params.Has("RESY") {
		if params.Has("WIDTH") || params.Has("HEIGHT") {
			return Grid{}, parameterError(owscore.Fail(owscore.InvalidParameter, "RESX", "Choose either WIDTH and HEIGHT or RESX and RESY"), SizeConflict)
		}

		rx := resolution(&r, "RESX")
		ry := resolution(&r, "RESY")
		if r.Err != nil {
			return Grid{}, parameterError(r.Err, Resolution)
		}
		cols, east := coveringAxis(bounds.MinX, bounds.MaxX, rx)
		rows, south := coveringAxis(-bounds.MaxY, -bounds.MinY, ry)
		if cols >= 1<<64 {
			return Grid{}, parameterError(owscore.Invalid("RESX"), Resolution)
		}
		if rows >= 1<<64 {
			return Grid{}, parameterError(owscore.Invalid("RESY"), Resolution)
		}
		grid.Width, grid.Height = uint64(cols), uint64(rows)
		grid.Bounds.MaxX, grid.Bounds.MinY = east, -south
	} else {
		grid.Width = r.Uint("WIDTH", true, 0)
		if grid.Width == 0 {
			r.SetError(owscore.Invalid("WIDTH"))
		}
		grid.Height = r.Uint("HEIGHT", true, 0)
		if grid.Height == 0 {
			r.SetError(owscore.Invalid("HEIGHT"))
		}
		if r.Err != nil {
			return Grid{}, parameterError(r.Err, SizeFormat)
		}
	}
	return grid, nil
}

func outputFormat(formats []Format, wanted string) (Format, bool) {
	for _, f := range formats {
		if wanted == f.Name {
			return f, true
		}
	}
	var match Format
	for _, f := range formats {
		if wanted == f.MediaType {
			if match.Name != "" {
				return Format{}, false
			}
			match = f
		}
	}
	return match, match.Name != ""
}

func extentError(reason ParameterReason) error {
	return parameterError(owscore.Fail(owscore.InvalidParameter, "BBOX", "BBOX must be a finite XY extent that intersects the coverage"), reason)
}

func parseExtent(params kvp.Params) (Bounds, error) {
	r := kvp.Reader{Params: params}
	if method := r.String("INTERPOLATION", false, false); method != "" && !strings.EqualFold(method, nearestNeighbor) {
		r.SetError(owscore.Invalid("INTERPOLATION"))
	}
	if media := r.String("EXCEPTIONS", false, false); media != "" && media != ExceptionMediaType {
		r.SetError(owscore.Invalid("EXCEPTIONS"))
	}
	for _, field := range []string{"TIME", "DEPTH", "RESZ"} {
		if params.Has(field) {
			r.SetError(owscore.Invalid(field))
		}
	}
	if r.Err != nil {
		return Bounds{}, r.Err
	}
	input := r.String("BBOX", true, false)
	if r.Err != nil {
		return Bounds{}, parameterError(r.Err, BBoxFormat)
	}
	if strings.Count(input, ",") != 3 {
		return Bounds{}, extentError(BBoxFormat)
	}
	b := Bounds{}
	for _, coordinate := range []*float64{&b.MinX, &b.MinY, &b.MaxX, &b.MaxY} {
		field, remaining, _ := strings.Cut(input, ",")
		value, ok := decimal(field)
		if !ok {
			return Bounds{}, extentError(BBoxFormat)
		}
		*coordinate, input = value, remaining
	}
	if !b.valid() {
		return Bounds{}, extentError(BBoxRange)
	}
	return b, nil
}

func resolution(r *kvp.Reader, field string) float64 {
	number, ok := decimal(r.String(field, true, false))
	if !ok || number <= 0 {
		r.SetError(owscore.Invalid(field))
	}
	return number
}

func decimal(raw string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	return value, err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) && !strings.ContainsAny(raw, "xX_")
}

func coveringAxis(start, end, spacing float64) (count, last float64) {
	span := end - start
	count = max(1, math.Ceil(span/spacing))
	// After cancellation the endpoint can have much finer precision than
	// the span. Allow a span step each for rounded bounds and resolution,
	// but never snap a gap of half a pixel or more.
	tolerance := 2 * (span - math.Nextafter(span, 0))
	aligned := func(edge float64) bool {
		gap := math.Abs(edge - end)
		return gap < spacing/2 && (math.Nextafter(edge, end) == end || gap <= tolerance)
	}
	if count > 1 && count < 1<<53 {
		previous := math.FMA(count-1, spacing, start)
		if previous >= end || aligned(previous) {
			return count - 1, end
		}
	}
	last = math.FMA(count, spacing, start)
	if aligned(last) {
		return count, end
	}
	return count, max(end, last)
}

func geographic(crs string) bool {
	switch crs {
	case "EPSG:4326", "urn:ogc:def:crs:EPSG::4326", "http://www.opengis.net/def/crs/EPSG/0/4326", "CRS:84", common.CRS84, crs84:
		return true
	}
	return false
}

func (b Bounds) valid() bool {
	return b.MinX < b.MaxX && b.MinY < b.MaxY && !math.IsInf(b.MaxX-b.MinX, 0) && !math.IsInf(b.MaxY-b.MinY, 0)
}

func (b Bounds) overlaps(other Bounds) bool {
	return b.MinX < other.MaxX && b.MaxX > other.MinX && b.MinY < other.MaxY && b.MaxY > other.MinY
}

func (b Bounds) withinWGS84() bool {
	return b.MinX >= -180 && b.MaxX <= 180 && b.MinY >= -90 && b.MaxY <= 90
}

func (g Grid) valid() bool {
	return g.Width > 0 && g.Height > 0 && g.Bounds.valid() && g.resX() > 0 && g.resY() > 0
}

func (g Grid) resX() float64 { return (g.Bounds.MaxX - g.Bounds.MinX) / float64(g.Width) }

func (g Grid) resY() float64 { return (g.Bounds.MaxY - g.Bounds.MinY) / float64(g.Height) }
