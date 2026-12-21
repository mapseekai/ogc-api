// Package wfs implements a read-only WFS 2.0.0 profile with host-provided data.
package wfs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/exception"
	"github.com/mapseekai/ogc-api/internal/xmlutil"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
)

const (
	// Version identifies the WFS wire version supported by this package.
	Version = "2.0.0"
	// GML32 is the default GetFeature media type.
	GML32 = "application/gml+xml; version=3.2"

	getCapabilities     = "GetCapabilities"
	describeFeatureType = "DescribeFeatureType"
	getFeature          = "GetFeature"
	wfsNS               = "http://www.opengis.net/wfs/2.0"
	owsNS               = "http://www.opengis.net/ows/1.1"
	fesNS               = "http://www.opengis.net/fes/2.0"
	gmlNS               = "http://www.opengis.net/gml/3.2"
	xsdNS               = "http://www.w3.org/2001/XMLSchema"
	xsiNS               = "http://www.w3.org/2001/XMLSchema-instance"
	xlinkNS             = "http://www.w3.org/1999/xlink"
	xmlMedia            = "application/xml"
)

// Config binds trusted metadata and a query callback to an endpoint. The host
// selects the visible catalog and enforces authorization before calling Handle.
type Config struct {
	// ExceptionPolicy customizes public OWS reports for this engine.
	ExceptionPolicy exception.Policy
	// Endpoint is a public absolute HTTP(S) URL without credentials, query or fragment.
	Endpoint string
	// PageEndpoint optionally replaces Endpoint for pagination. The host
	// must consume fixed non-WFS query fields before parsing a page request.
	PageEndpoint string
	// PageFilter may replace a bound FES comparison filter with one declared
	// FilterExtensions parameter on both continuation links. Return a zero
	// FilterExtension to keep FILTER. The host must preserve filter semantics,
	// treat Query as immutable and support concurrent calls. The engine controls
	// the target, resource scope and offsets. No callback runs for hits or when
	// no link is needed.
	PageFilter func(context.Context, Query) (FilterExtension, error)
	// LowercasePageKeys lowercases generated query keys, including the
	// extension name. Fixed PageEndpoint keys keep their original spelling.
	LowercasePageKeys bool
	// MaxPageOffset omits generated links with STARTINDEX above this value.
	// Zero is unlimited. Incoming requests retain the full uint64 range.
	MaxPageOffset uint64
	// PreviousFromStartIndex computes the previous link from the requested
	// STARTINDEX. By default, it uses the smaller of STARTINDEX and NumberMatched.
	PreviousFromStartIndex bool
	// OutputFormats restricts GetFeature to GML32 and/or common.GeoJSON.
	// Nil enables both. GML32 remains the default for requests without a format.
	OutputFormats []string
	// Namespace is the single application namespace used for all collections.
	Namespace string
	// Prefix defaults to "app".
	Prefix      string
	Service     owscore.Service
	Collections []Collection
	Reader      Reader
	// Limits governs GET query and POST body sizes, parameter and collection
	// counts, and the capabilities/schema byte budget. Zero fields use owscore defaults.
	Limits owscore.Limits
	// DefaultCount and MaxCount default to 100 and 10,000. Explicit zero COUNT
	// remains a valid request that returns a total without any features.
	DefaultCount uint64
	MaxCount     uint64
	// MaxResponseBytes defaults to 32 MiB and bounds a complete feature response.
	MaxResponseBytes int
	// FilterExtensions lists scalar GET parameters that the Reader accepts as
	// alternatives to FILTER, BBOX and RESOURCEID. The Reader must validate and
	// apply them. New copies the names. The default accepts no extensions.
	FilterExtensions []string
	// MultilineFilterExtensions permits CR and LF in a subset of FilterExtensions,
	// for both requests and PageFilter results. New copies the names and matches
	// them case-insensitively. By default, all extensions are single-line.
	MultilineFilterExtensions []string
	// WhitespaceFilterExtensions permits nonempty whitespace-only values in a
	// subset of FilterExtensions, for requests and PageFilter results. New copies
	// the names and matches them case-insensitively. CR and LF still require
	// MultilineFilterExtensions.
	WhitespaceFilterExtensions []string
	// AllowCrossingBBox accepts CRS84 GetFeature windows that cross the
	// antimeridian. The Reader must interpret west > east as a wrapped interval.
	// Collection bounds still require west <= east.
	AllowCrossingBBox bool
	// XMLFilter maps selected FES references before the Reader is called.
	XMLFilter XMLFilterMapping
	// GeoJSON controls the application/geo+json representation of GetFeature.
	GeoJSON GeoJSONOptions
	// GeoJSONID maps a Reader ID to its stable public GeoJSON ID. It must be
	// safe for concurrent calls and must not map different IDs to the same
	// value. Raw and preserved features must already contain this public ID.
	// The callback does not change GML, queries or ResourceId resolution.
	GeoJSONID func(ctx context.Context, collectionID, readerID string) (string, error)
}

// Collection describes a host collection and the fields published in its XSD.
// The default element name is XMLName(ID). Bounds, if supplied, are two
// longitude/latitude corners ordered west, south, east, north in CRS84.
type Collection struct {
	ID       string
	Title    string
	Abstract string
	Bounds   []float64
	Fields   []Field
	// RawGeoJSONFields is the static property allowlist for RawFeatures,
	// keyed by original GeoJSON property names. Nil uses Fields. An empty
	// map declares no properties. New copies it. It does not affect GML, XSD,
	// filters or typed feature output.
	RawGeoJSONFields map[string]RawGeoJSONField
	// RawGeoJSONExtraField approves a property absent from RawGeoJSONFields
	// by returning its allowed JSONKind. A zero kind denies the property.
	// It requires RawFeatures and a non-nil RawGeoJSONFields map. The
	// callback must honor cancellation and be safe for concurrent calls.
	RawGeoJSONExtraField func(ctx context.Context, name string) JSONKind
	// Dimensions is 2 (the default when omitted) for CRS84 or 3 for CRS84h.
	Dimensions  int
	Publication Publication
}

// Field names a nullable scalar property using its original host name. String,
// Integer (signed 64-bit), Number (finite double by default), Boolean, Date and Timestamp
// are supported. Geometry is published separately as a GML property.
type Field struct {
	Name string
	Type cql2.Type
	// FilterType overrides Type for FES comparisons and null tests only. It
	// must be a supported scalar type. The default uses the published Type.
	FilterType cql2.Type
	// ExactNumberOutput validates Number properties with cql2.ParseNumberLiteral
	// and writes the JSON token unchanged, even outside the float64 range.
	// The schema remains xsd:double. This option does not affect FES binding.
	ExactNumberOutput bool
}

// Input is an HTTP request supplied by a host transport. Body is read once for
// POST and remains owned by the host. RawQuery contains the escaped GET query.
type Input struct {
	Method      string
	RawQuery    string
	ContentType string
	Body        io.Reader
}

// Query selects one collection. ResourceIDs contain original, decoded feature
// IDs. Filter is a typed FES expression using original field names. BBox is in
// CRS84 west, south, east, north order. With Config.AllowCrossingBBox the west
// longitude may exceed the east longitude. At most one of ResourceIDs, Filter,
// BBox or FilterExtension is present.
type Query struct {
	CollectionID string
	ResourceIDs  []string
	Filter       *cql2.Expression
	BBox         []float64
	StartIndex   uint64
	Count        uint64
	Hits         bool
	// FilterExtension carries the requested alternative filter for the host to evaluate.
	FilterExtension FilterExtension
}

// Feature is a host result. ID is a stable nonempty UTF-8 ID in the collection.
// Geometry is GeoJSON in the collection's declared CRS and dimensionality.
// Properties are nullable JSON scalars keyed by the original field name. Nil
// geometry and explicit JSON null are equivalent. Omitted properties stay omitted.
type Feature struct {
	ID         string
	Geometry   json.RawMessage
	Properties map[string]json.RawMessage
	// GeoJSON is the complete original Feature. With PreserveFeatures the
	// geometry and properties must match the separate fields. With RawFeatures
	// supply only ID and GeoJSON. The reader transfers ownership with the page.
	GeoJSON json.RawMessage
}

// Page contains at most Query.Count results and the exact total before paging.
// All features must have distinct IDs and follow a deterministic host order.
type Page struct {
	Features      []Feature
	NumberMatched uint64
}

// Reader evaluates the typed selector and pages the matching, visible features.
// Hits requests arrive with zero StartIndex and Count. A zero Count requires
// just the total. Readers must honor cancellation, support concurrent calls,
// treat Query as immutable, and transfer ownership of the returned page.
type Reader func(context.Context, Query) (Page, error)

// Engine owns an immutable catalog and encodes WFS requests and responses.
// Requests may run concurrently if the Reader supports concurrent calls.
type Engine struct {
	exceptionPolicy exception.Policy
	endpoint        string

	pageEndpoint           string
	pageParameters         int
	pageFilter             func(context.Context, Query) (FilterExtension, error)
	lowerPageKeys          bool
	maxPageOffset          uint64
	previousFromStartIndex bool

	formats          []string
	byIDPrefix       map[string]*featureType
	namespace        string
	prefix           string
	reader           Reader
	limits           owscore.Limits
	defaultCount     uint64
	maxCount         uint64
	maxResponseBytes int
	stagePolicy      stagePolicy
	xmlFilter        XMLFilterMapping
	geoJSON          GeoJSONOptions
	geoJSONID        func(context.Context, string, string) (string, error)
	types            []*featureType
	byName           map[string]*featureType
	capabilities     []byte
}

// New validates and copies the catalog before exposing it to concurrent requests.
func New(cfg Config) (*Engine, error) {
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Hostname() == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.ForceQuery || strings.Contains(cfg.Endpoint, "#") || !xmlutil.ValidText(cfg.Endpoint) {
		return nil, fmt.Errorf("WFS endpoint must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	if !validNamespace(cfg.Namespace) {
		return nil, fmt.Errorf("invalid WFS application namespace")
	}
	if slices.Contains([]string{wfsNS, owsNS, fesNS, gmlNS, xsdNS, xsiNS, xlinkNS, "http://www.w3.org/XML/1998/namespace", "http://www.w3.org/2000/xmlns/"}, cfg.Namespace) {
		return nil, fmt.Errorf("reserved WFS application namespace")
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "app"
	}
	if !validPrefix(cfg.Prefix) {
		return nil, fmt.Errorf("invalid WFS application prefix")
	}
	if err := cfg.ExceptionPolicy.Validate(owscore.WFS); err != nil {
		return nil, err
	}
	if err := cfg.Limits.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.XMLFilter.NumberLimits.Validate(); err != nil {
		return nil, err
	}
	if cfg.XMLFilter.NumberLimits != (cql2.NumberLimits{}) &&
		!cfg.XMLFilter.ExactNumbers && !cfg.XMLFilter.PreserveNumberSpelling && !cfg.XMLFilter.LexicalNumbers {
		return nil, fmt.Errorf("WFS number limits require exact or lexical numbers")
	}
	if cfg.DefaultCount == 0 {
		cfg.DefaultCount = 100
	}
	if cfg.MaxCount == 0 {
		cfg.MaxCount = 10000
	}
	if cfg.DefaultCount > cfg.MaxCount || cfg.MaxResponseBytes < 0 || cfg.GeoJSON.MaxFeatureBytes < 0 {
		return nil, fmt.Errorf("invalid WFS result limits")
	}
	if cfg.MaxResponseBytes == 0 {
		cfg.MaxResponseBytes = 32 << 20
	}
	if cfg.GeoJSON.MaxFeatureBytes == 0 {
		cfg.GeoJSON.MaxFeatureBytes = cfg.MaxResponseBytes
	}
	if cfg.GeoJSON.RawFeatures != nil {
		if cfg.GeoJSON.PreserveFeatures {
			return nil, fmt.Errorf("RawFeatures and PreserveFeatures are mutually exclusive")
		}
		policy := *cfg.GeoJSON.RawFeatures
		cfg.GeoJSON.RawFeatures = &policy
	}
	limits := cfg.Limits.Defaults()
	if cfg.Reader == nil || len(cfg.Collections) == 0 || len(cfg.Collections) > limits.MaxLayers {
		return nil, fmt.Errorf("WFS requires a reader and a nonempty collection catalog within the configured limit")
	}
	e := &Engine{
		exceptionPolicy: cfg.ExceptionPolicy,
		endpoint:        endpoint.String(), namespace: cfg.Namespace, prefix: cfg.Prefix, reader: cfg.Reader, limits: limits,
		defaultCount: cfg.DefaultCount, maxCount: cfg.MaxCount, maxResponseBytes: cfg.MaxResponseBytes,
		xmlFilter: cfg.XMLFilter, geoJSON: cfg.GeoJSON, geoJSONID: cfg.GeoJSONID,
		byName: make(map[string]*featureType, len(cfg.Collections)),
	}
	e.stagePolicy, err = (StageOptions{
		FilterExtensions:           cfg.FilterExtensions,
		MultilineFilterExtensions:  cfg.MultilineFilterExtensions,
		WhitespaceFilterExtensions: cfg.WhitespaceFilterExtensions,
		AllowCrossingBBox:          cfg.AllowCrossingBBox,
	}).policy()
	if err != nil {
		return nil, err
	}
	if err := e.configurePublication(cfg); err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(cfg.Collections))
	e.byIDPrefix = make(map[string]*featureType)
	for _, collection := range cfg.Collections {
		ft, err := newFeatureType(collection)
		if err != nil {
			return nil, err
		}
		if err := ft.configureRawFields(collection, cfg.GeoJSON.RawFeatures); err != nil {
			return nil, err
		}
		if ids[ft.id] || e.byName[ft.name] != nil {
			return nil, fmt.Errorf("duplicate collection %q", collection.ID)
		}
		ids[ft.id] = true
		if ft.featurePrefix != "" {
			if e.byIDPrefix[ft.featurePrefix] != nil {
				return nil, fmt.Errorf("duplicate WFS feature ID prefix")
			}
			e.byIDPrefix[ft.featurePrefix] = ft
		}
		e.types = append(e.types, ft)
		e.byName[ft.name] = ft
	}
	for _, ft := range e.types {
		if name := ft.encodedIDCollection; name != "" {
			if (name != ft.id && ids[name]) || (name != ft.name && e.byName[name] != nil) || e.byIDPrefix["f_"+name] != nil {
				return nil, fmt.Errorf("conflicting WFS encoded ID collection %q", name)
			}
			e.byIDPrefix["f_"+name] = ft
		}
		if e.byIDPrefix[ft.geometryPrefix] != nil {
			return nil, fmt.Errorf("conflicting WFS geometry and feature ID prefixes")
		}
	}
	e.capabilities, err = e.encodeCapabilities(cfg.Service)
	if err != nil {
		return nil, fmt.Errorf("WFS capabilities: %w", err)
	}
	return e, nil
}

// Handle dispatches WFS GET KVP and POST XML requests. Protocol errors return
// an OWS exception plan. The transport must call Plan.Finish on every path.
func (e *Engine) Handle(ctx context.Context, input Input) (*response.Plan, error) {
	if input.Method != http.MethodGet && input.Method != http.MethodPost {
		plan, err := exceptionPlan(owscore.Fail(owscore.UnsupportedOperation, "METHOD", "Use GET or POST"), http.StatusMethodNotAllowed, e.exceptionPolicy)
		if plan != nil {
			plan.Headers["Allow"] = "GET, POST"
		}
		return plan, err
	}
	staged, err := stage(ctx, input, e.limits, e.stagePolicy)
	if err != nil {
		return EncodeException(err, e.exceptionPolicy)
	}
	if staged.invalidFilter {
		return EncodeException(owscore.Invalid("FILTER"), e.exceptionPolicy)
	}
	req, err := e.bindWire(ctx, staged.route.wire, false)
	if err != nil {
		return EncodeException(err, e.exceptionPolicy)
	}
	return e.execute(ctx, req)
}

// HandleParsed binds a parsed request to this engine's authorized catalog and
// limits. It never reads the input body. Call Plan.Finish on each returned plan.
func (e *Engine) HandleParsed(ctx context.Context, parsed ParsedRequest) (*response.Plan, error) {
	req, err := e.bind(ctx, parsed)
	if err != nil {
		return EncodeException(err, e.exceptionPolicy)
	}
	return e.execute(ctx, req)
}

func (e *Engine) execute(ctx context.Context, req request) (*response.Plan, error) {
	if err := ctx.Err(); err != nil {
		return EncodeException(err, e.exceptionPolicy)
	}
	media := xmlMedia
	var data []byte
	var err error
	switch req.operation {
	case getCapabilities:
		data = e.capabilities
	case describeFeatureType:
		data, err = e.encodeSchema(req.types)
	case getFeature:
		media = req.media
		data, err = e.getFeatures(ctx, req)
	}
	if err != nil {
		return EncodeException(err, e.exceptionPolicy)
	}
	return response.NewResult(response.Bytes(media, data), response.Conditions{}, false)
}

type featureType struct {
	id                            string
	name                          string
	title                         string
	abstract                      string
	bounds                        []float64
	crs                           string
	label                         string
	otherCRS                      []string
	featurePrefix, geometryPrefix string
	encodedIDCollection           string
	publicFields                  map[string]string
	dimensions                    int
	fields                        []Field
	byProperty                    map[string]Field
	rawFields                     map[string]RawGeoJSONField
	rawExtraField                 func(context.Context, string) JSONKind
}

func newFeatureType(collection Collection) (*featureType, error) {
	if !validID(collection.ID) || !xmlutil.ValidText(collection.Title) || !xmlutil.ValidText(collection.Abstract) {
		return nil, fmt.Errorf("invalid WFS collection metadata")
	}
	if collection.Bounds != nil && (len(collection.Bounds) != 4 || common.ValidateBBox(collection.Bounds, true) != nil || collection.Bounds[0] > collection.Bounds[2]) {
		return nil, fmt.Errorf("collection %q requires ordered 2D CRS84 bounds", collection.ID)
	}
	ft := &featureType{
		id: collection.ID, name: XMLName(collection.ID), title: collection.Title,
		abstract: collection.Abstract, bounds: slices.Clone(collection.Bounds), fields: slices.Clone(collection.Fields),
		byProperty: make(map[string]Field, len(collection.Fields)), dimensions: collection.Dimensions,
	}
	if ft.title == "" && !collection.Publication.PreserveEmptyTitle {
		ft.title = collection.ID
		if !xmlutil.ValidText(ft.title) {
			ft.title = ft.name
		}
	}
	switch ft.dimensions {
	case 0, 2:
		ft.crs, ft.dimensions = common.CRS84, 2
	case 3:
		ft.crs = common.CRS84h
	default:
		return nil, fmt.Errorf("collection %q requires dimension 2 or 3", collection.ID)
	}
	if err := ft.publish(collection.Publication); err != nil {
		return nil, err
	}
	return ft, nil
}

func (e *Engine) getFeatures(ctx context.Context, req request) ([]byte, error) {
	page, err := e.reader(ctx, req.query)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	returned := uint64(len(page.Features))
	remaining := page.NumberMatched - min(page.NumberMatched, req.query.StartIndex)
	if returned > req.query.Count || returned > remaining || (returned == 0 && req.query.Count != 0 && remaining != 0) {
		return nil, fmt.Errorf("WFS provider page does not match its count, offset or total")
	}
	if len(req.query.ResourceIDs) > 0 && page.NumberMatched > uint64(len(req.query.ResourceIDs)) {
		return nil, fmt.Errorf("WFS provider total exceeds the selected resource IDs")
	}
	return e.encodeFeatures(ctx, req, page, time.Now().UTC())
}

// EncodeException returns the same bounded OWS report as Engine.Handle for
// a host failure. The caller must finish a returned plan. Invalid policies
// and encoding failures return an error without a plan.
func EncodeException(err error, policy exception.Policy) (*response.Plan, error) {
	return exceptionPlan(err, 0, policy)
}

func exceptionPlan(err error, status int, policy exception.Policy) (*response.Plan, error) {
	public := owscore.PublicError(err)
	if status == 0 {
		status = exception.Status(owscore.Meta{Protocol: owscore.WFS}, public)
		switch {
		case public.Kind == owscore.TooLarge && public.Locator == "XML":
			status = http.StatusRequestEntityTooLarge
		case public.Kind == owscore.InvalidParameter && public.Locator == "Content-Type":
			status = http.StatusUnsupportedMediaType
		}
	}
	code := string(public.Kind)
	switch public.Kind {
	case owscore.MissingParameter, owscore.InvalidParameter, owscore.VersionMismatch, owscore.UnsupportedOperation:
	case owscore.InvalidCRS, owscore.InvalidFormat, owscore.LayerNotDefined:
		code = string(owscore.InvalidParameter)
	default:
		code = string(owscore.Internal)
	}
	if err := policy.Validate(owscore.WFS); err != nil {
		return nil, err
	}
	version := policy.Version
	if version == "" {
		version = Version
	}
	include := public.Locator != "" && len(public.Locator) <= 256 && (code == string(owscore.MissingParameter) || code == string(owscore.InvalidParameter) || code == string(owscore.UnsupportedOperation))
	d, err := policy.Apply(owscore.Meta{Protocol: owscore.WFS, Version: Version}, public.Kind, exception.Details{
		Code: code, IncludeLocator: include, Locator: public.Locator, Status: status, ContentType: xmlMedia, Message: public.Message})
	if err != nil {
		return nil, err
	}
	attrs := []xmlutil.Attr{xmlutil.A("exceptionCode", d.Code)}
	if d.IncludeLocator {
		attrs = append(attrs, xmlutil.A("locator", d.Locator))
	}
	w := xmlutil.New(64 << 10)
	w.Start("ows:ExceptionReport", xmlutil.A("xmlns:ows", owsNS), xmlutil.A("version", version))
	w.Start("ows:Exception", attrs...)
	w.Element("ows:ExceptionText", d.Message)
	w.End()
	w.End()
	data, err := w.Bytes()
	if err != nil {
		return nil, err
	}
	plan, err := response.NewResult(response.Bytes(d.ContentType, data), response.Conditions{}, false)
	if err != nil {
		return nil, err
	}
	plan.Status, plan.ProtocolError = d.Status, public
	return plan, nil
}
