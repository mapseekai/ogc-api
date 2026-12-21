// Package wcs serves WCS 1.0.0 GET requests for two-dimensional, north-up grids.
package wcs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/kvp"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

// Version is the WCS version used for requests and discovery documents.
const Version = "1.0.0"

// Bounds is an extent in XY order. For EPSG:4326, supply longitude then latitude here.
type Bounds struct {
	MinX, MinY, MaxX, MaxY float64
}

// Grid describes a north-up raster. Bounds are the outside edges of the pixels.
type Grid struct {
	Bounds        Bounds
	Width, Height uint64
}

// Format binds a WCS format name, such as GeoTIFF, to an HTTP media type.
type Format struct {
	Name      string
	MediaType string
}

// RangeSet describes the cell values. Empty Name and Title default to "values"
// and "Coverage values". NoData is the optional literal for missing samples.
type RangeSet struct {
	Name, Title, NoData string
}

// Coverage describes one offering available within the host's authorized view.
// WGS84Bounds are longitude/latitude in decimal degrees. NativeCRS determines
// the coordinate system for NativeGrid and requests. EPSG:4326 and CRS84 grids
// must be within longitude/latitude limits. NativeFormat is optional.
type Coverage struct {
	ID, Title, Description string
	WGS84Bounds            Bounds
	NativeCRS              string
	NativeGrid             Grid
	Range                  RangeSet
	NativeFormat           string
	Formats                []Format
}

// Window specifies the output grid and representation passed to the reader.
// It can extend beyond the native coverage. The reader fills cells outside the
// native coverage with no-data and uses nearest-neighbor resampling as needed.
type Window struct {
	CoverageID string
	CRS        string
	Grid       Grid
	Format     Format
}

// Reader supplies the encoded coverage in the requested format. It must be
// safe for concurrent use. Ownership of the returned payload transfers to the
// service even when the reader returns an error. Streams must honor ctx.
type Reader func(ctx context.Context, window Window) (response.Payload, error)

// Config binds coverage descriptions to a reader. Endpoint is the trusted
// public HTTP(S) URL; it may include fixed vendor parameters. Limits uses the
// owscore defaults for zero fields. MaxLayers bounds explicit description lists
// and MaxCapabilitiesBytes bounds either XML metadata response.
type Config struct {
	// ExceptionPolicy customizes the bounded ServiceExceptionReport.
	ExceptionPolicy exception.Policy
	ParsePolicy     ParsePolicy
	Service         owscore.Service
	Endpoint        string
	Coverages       []Coverage
	Reader          Reader
	Limits          owscore.Limits
}

// Service is an immutable WCS service. Construct it with New.
type Service struct {
	config Config
	byID   map[string]int
}

// New validates and copies the service's metadata. The reader stays shared.
func New(config Config) (*Service, error) {
	if config.Reader == nil || len(config.Coverages) == 0 {
		return nil, errors.New("WCS requires a reader and at least one coverage")
	}
	if err := config.Limits.Validate(); err != nil {
		return nil, err
	}
	endpoint, err := endpointPrefix(config.Endpoint, config.Limits)
	if err != nil {
		return nil, err
	}
	if err := config.ExceptionPolicy.Validate(owscore.WCS); err != nil {
		return nil, err
	}
	config.ParsePolicy, err = config.ParsePolicy.prepare()
	if err != nil {
		return nil, err
	}
	config.Endpoint = endpoint
	config.Limits = config.Limits.Defaults()
	config.Service.Keywords = slices.Clone(config.Service.Keywords)
	config.Coverages = slices.Clone(config.Coverages)
	byID := make(map[string]int, len(config.Coverages))
	for i, coverage := range config.Coverages {
		if err := validateCoverage(coverage); err != nil {
			return nil, fmt.Errorf("WCS coverage %q: %w", coverage.ID, err)
		}
		if _, exists := byID[coverage.ID]; exists {
			return nil, fmt.Errorf("duplicate WCS coverage %q", coverage.ID)
		}
		byID[coverage.ID] = i
		config.Coverages[i].Formats = slices.Clone(coverage.Formats)
	}
	return &Service{config: config, byID: byID}, nil
}

// Handle interprets an HTTP method and raw URL query. It returns an owned plan
// for either success or a service exception. The host must call Plan.Finish
// even if it does not send the response. Parent must be non-nil.
func (s *Service) Handle(parent context.Context, method, rawQuery string) *response.Plan {
	return s.handle(parent, method, rawQuery, nil)
}

// HandleDecoded accepts one entry per decoded occurrence in wire order.
// Use Items for COVERAGE identifiers containing literal commas. The host must
// bound wire bytes before decoding. The service checks decoded bytes and count.
// As with Handle, the caller must finish the plan.
func (s *Service) HandleDecoded(parent context.Context, method string, fields []kvp.DecodedParameter) *response.Plan {
	return s.handle(parent, method, "", fields)
}

func (s *Service) handle(parent context.Context, method, rawQuery string, fields []kvp.DecodedParameter) *response.Plan {
	if method != http.MethodGet {
		plan := exceptionPlan(http.StatusMethodNotAllowed, owscore.Fail(owscore.UnsupportedOperation, "REQUEST", "Only HTTP GET is supported"), s.config.ExceptionPolicy)
		plan.Headers["Allow"] = http.MethodGet
		return plan
	}
	var params kvp.Params
	var err error
	if fields == nil {
		params, err = kvp.Parse(rawQuery, s.config.Limits)
	} else {
		params, err = kvp.FromDecoded(fields, s.config.Limits)
	}
	if err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	if err := parent.Err(); err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	request, err := s.config.ParsePolicy.parse(params, s.config.Limits, s.byID)
	if err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	return s.execute(parent, request)
}

func (s *Service) execute(ctx context.Context, request ParsedRequest) *response.Plan {
	var err error
	var data []byte
	switch request.operation {
	case getCapabilities:
		data, err = s.capabilities(request.section)
	case describeCoverage:
		data, err = s.describe(request.ids)
	case getCoverage:
		return s.read(ctx, request)
	}
	if err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	return response.New(http.StatusOK, response.Bytes("application/xml", data))
}

func (s *Service) read(ctx context.Context, request ParsedRequest) *response.Plan {
	index, found := s.byID[request.ids[0]]
	if !found {
		return EncodeException(coverageUnavailable(), s.config.ExceptionPolicy)
	}
	window, err := request.window(s.config.Limits, &s.config.Coverages[index])
	if err != nil {
		return EncodeException(err, s.config.ExceptionPolicy)
	}
	payload, err := s.config.Reader(ctx, window)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = payload.Validate(window.Format.MediaType)
	}
	if err == nil && payload.Length == 0 {
		err = errors.New("coverage reader returned an empty payload")
	}
	if err != nil {
		return EncodeException(errors.Join(err, payload.Close()), s.config.ExceptionPolicy)
	}
	plan := response.New(http.StatusOK, payload)
	plan.Body = &coverageBody{
		Reader: response.Reader{Context: ctx, Source: plan.Body, Length: plan.Length},
		Closer: plan.Body,
	}
	return plan
}

func endpointPrefix(raw string, limits owscore.Limits) (string, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil || strings.Contains(raw, "#") {
		return "", errors.New("WCS requires a trusted absolute HTTP(S) endpoint without credentials or fragment")
	}
	params, err := kvp.Parse(endpoint.RawQuery, limits)
	if err != nil {
		return "", fmt.Errorf("WCS endpoint query: %w", err)
	}
	for name := range params.All() {
		switch name {
		case "SERVICE", "REQUEST", "VERSION", "COVERAGE", "SECTION", "UPDATESEQUENCE", "CRS", "RESPONSE_CRS", "FORMAT", "BBOX", "WIDTH", "HEIGHT", "RESX", "RESY", "EXCEPTIONS", "INTERPOLATION", "TIME", "DEPTH", "RESZ":
			return "", fmt.Errorf("WCS endpoint query cannot fix protocol parameter %s", name)
		}
	}
	if endpoint.RawQuery == "" {
		endpoint.ForceQuery = true
	} else if !strings.HasSuffix(endpoint.RawQuery, "&") {
		endpoint.RawQuery += "&"
	}
	return endpoint.String(), nil
}

func validateCoverage(c Coverage) error {
	if !common.ValidID(c.ID) || !xmlutil.ValidText(c.ID) || strings.TrimSpace(c.ID) == "" || !validToken(c.NativeCRS) {
		return errors.New("coverage requires a valid ID and native CRS")
	}
	if !c.WGS84Bounds.valid() || !c.WGS84Bounds.withinWGS84() {
		return errors.New("coverage requires valid WGS84 longitude/latitude bounds")
	}
	if !c.NativeGrid.valid() {
		return errors.New("coverage requires a finite native extent and positive grid dimensions")
	}
	if geographic(c.NativeCRS) && !c.NativeGrid.Bounds.withinWGS84() {
		return errors.New("native geographic grid is outside longitude/latitude limits")
	}
	if len(c.Formats) == 0 {
		return errors.New("coverage requires at least one format")
	}
	names := make(map[string]bool, len(c.Formats))
	for _, format := range c.Formats {
		media, _, err := mime.ParseMediaType(format.MediaType)
		if !validToken(format.Name) || names[format.Name] || err != nil || !strings.Contains(media, "/") || strings.ContainsAny(media, "*") || strings.ContainsAny(format.MediaType, "\r\n\x00") {
			return errors.New("coverage formats require unique names and concrete media types")
		}
		names[format.Name] = true
	}
	return nil
}

func validToken(value string) bool {
	return common.ValidID(value) && xmlutil.ValidText(value) && !strings.ContainsFunc(value, unicode.IsSpace)
}

type coverageBody struct {
	response.Reader
	io.Closer
}
