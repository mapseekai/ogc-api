package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/coverages"
	"github.com/mapseekai/ogc-api/features"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/maps"
	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/processes"
	"github.com/mapseekai/ogc-api/tiles"
)

// Collection combines a public description with independently optional external capabilities.
// A nil capability publishes metadata only. Providers are not copied and must be concurrency-safe.
type Collection struct {
	Metadata common.Collection
	Features *features.Service
	Map      *maps.Service
	Coverage *coverages.Service
	Tiles    []tiles.Service
}

// Catalog is mutable publication input. Build a new Snapshot before publishing any changes.
// MetadataBudget limits the total pre-encoded discovery documents; zero uses 64 MiB.
// Title and BaseURL are trusted public values and must not contain credentials.
type Catalog struct {
	// MetadataCacheControl defaults to private, no-cache to protect caller-specific catalogs.
	MetadataCacheControl string
	Processes            []processes.Service
	Jobs                 *processes.Jobs
	Title                string
	Description          string
	BaseURL              string
	Collections          []Collection
	MatrixSets           []tiles.MatrixSet
	// Map optionally binds the dataset map renderer. Its default bbox is the
	// dataset's CRS84 discovery extent. Layers select published collection maps.
	Map            *maps.Service
	MetadataBudget int
	// ConformsTo adds deployment-verified conformance class URIs. The host is
	// responsible for external backend behavior; the engine does not certify it.
	ConformsTo []string
	// CollectionPaging enables directory pagination and optional lazy metadata.
	// Nil preserves the pre-encoded complete static directory and its parameters.
	CollectionPaging *CollectionPaging
	// PreserveEmptyText includes title and description even when empty in landing and collection documents.
	PreserveEmptyText bool
	// ResolveCollection binds one visible ID for the trusted scope. Provider supplies page
	// IDs and positions. ResolveCollection supplies all public metadata and capabilities
	// for each listed or directly requested ID. Its links are regenerated.
	// It must honor cancellation and return common.ErrNotFound for hidden IDs.
	// Neither results nor permissions are cached across requests. Only explicitly
	// published bindings feed static discovery. Use EncodeDiscovery for each view.
	ResolveCollection func(ctx context.Context, scope, id string) (Collection, error)
}

// Snapshot owns immutable metadata, indexes and backend bindings. NewSnapshot constructs
// a usable value. The host must not close replaced providers until their in-flight requests finish.
type Snapshot struct {
	metadataCacheControl   string
	processes              map[string]processes.Service
	processIDs             []string // Sorted once at publication for paging and discovery.
	jobs                   *processes.Jobs
	baseURL                string
	basePath               string
	collections            map[string]collectionBinding
	grids                  map[string]gridBinding
	documents              map[string]document
	portrayal              *maps.Service
	collectionPaging       *CollectionPaging
	collectionDescriptions []common.Collection
	preserveEmptyText      bool
	resolve                func(context.Context, string, string) (Collection, error)
}

// NewSnapshot validates, copies and pre-encodes resource metadata outside the request path.
// The input must not change during this call. Publication never invokes a provider.
func NewSnapshot(catalog Catalog) (*Snapshot, error) {
	endpoint, err := parseBaseURL(catalog.BaseURL)
	if err != nil {
		return nil, err
	}
	if catalog.Title == "" && !catalog.PreserveEmptyText {
		return nil, fmt.Errorf("API title is required")
	}
	budget := catalog.MetadataBudget
	if budget == 0 {
		budget = 64 << 20
	}
	if budget < 1 {
		return nil, fmt.Errorf("invalid metadata budget")
	}
	if len(catalog.Collections) > budget || len(catalog.MatrixSets) > budget || len(catalog.Processes) > budget {
		return nil, jsonutil.ErrTooLarge
	}
	if err := jsonutil.CheckSize(append([]string{catalog.Title, catalog.Description, catalog.BaseURL}, catalog.ConformsTo...), budget); err != nil {
		return nil, err
	}
	for _, class := range catalog.ConformsTo {
		if _, err := parseConformanceClass(class); err != nil {
			return nil, err
		}
	}
	snapshot := &Snapshot{preserveEmptyText: catalog.PreserveEmptyText, baseURL: strings.TrimSuffix(endpoint.String(), "/"), basePath: strings.TrimSuffix(endpoint.EscapedPath(), "/"),
		collections: make(map[string]collectionBinding, len(catalog.Collections)), grids: make(map[string]gridBinding, len(catalog.MatrixSets)), documents: make(map[string]document)}
	snapshot.metadataCacheControl = catalog.MetadataCacheControl
	if catalog.ResolveCollection != nil {
		if catalog.CollectionPaging == nil || catalog.CollectionPaging.Provider == nil {
			return nil, fmt.Errorf("collection resolver requires a directory provider")
		}
		snapshot.resolve = catalog.ResolveCollection
	}
	if catalog.CollectionPaging != nil {
		policy, err := catalog.CollectionPaging.prepare()
		if err != nil {
			return nil, err
		}
		snapshot.collectionPaging = &policy
	}
	if snapshot.metadataCacheControl == "" {
		snapshot.metadataCacheControl = "private, no-cache"
	}
	for _, char := range snapshot.metadataCacheControl {
		if char < 32 || char == 127 {
			return nil, fmt.Errorf("invalid metadata cache control")
		}
	}
	add := snapshot.documentWriter(&budget, jsonDocument)
	if err := snapshot.prepareGrids(catalog.MatrixSets, &budget, add); err != nil {
		return nil, err
	}
	descriptions, hasFeatures, hasTiles, err := snapshot.prepareCollections(catalog.Collections, &budget, add)
	if err != nil {
		return nil, err
	}
	if snapshot.collectionPaging != nil {
		snapshot.collectionDescriptions = descriptions
	}
	if catalog.Map != nil {
		service, err := catalog.Map.Prepare()
		if err != nil {
			return nil, err
		}
		count := 0
		for _, collection := range snapshot.collections {
			if collection.portrayal != nil {
				count++
			}
		}
		if count == 0 || count > service.Limits.MaxLayers {
			return nil, fmt.Errorf("dataset map requires a nonempty collection map selection within layer limits")
		}
		snapshot.portrayal = &service
	}
	if err := snapshot.prepareProcesses(catalog.Processes, catalog.Jobs, &budget, add); err != nil {
		return nil, err
	}
	if slices.Contains(catalog.ConformsTo, features.CRSConformance) {
		if !hasFeatures {
			return nil, fmt.Errorf("part 2 assertion requires a feature reader")
		}
		for _, collection := range snapshot.collections {
			if collection.features != nil && collection.features.Options.CRS == nil {
				return nil, fmt.Errorf("part 2 assertion requires CRS policy on every feature collection")
			}
		}
	}
	if err := snapshot.encodeDiscovery(catalog.Title, catalog.Description, descriptions, hasFeatures, hasTiles, catalog.ConformsTo, add); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// Static returns the same publication for every scope. It does not authorize requests.
func Static(snapshot *Snapshot) CatalogProvider {
	return func(context.Context, string) (*Snapshot, error) {
		if snapshot == nil || snapshot.baseURL == "" {
			return nil, fmt.Errorf("nil or uninitialized API snapshot")
		}
		return snapshot, nil
	}
}

// AtomicCatalog atomically publishes metadata and backend bindings as one unit.
// Its zero value contains no publication. Do not copy after first use.
// This is a single visibility domain; hosts with per-user visibility supply a CatalogProvider.
type AtomicCatalog struct{ current atomic.Pointer[Snapshot] }

// Publish replaces the current publication without locking readers. Existing requests
// retain their original snapshot; it never closes or reconfigures a backend.
func (c *AtomicCatalog) Publish(snapshot *Snapshot) error {
	if snapshot == nil || snapshot.baseURL == "" {
		return fmt.Errorf("nil or uninitialized API snapshot")
	}
	c.current.Store(snapshot)
	return nil
}

// Load implements CatalogProvider and returns the current immutable publication.
func (c *AtomicCatalog) Load(ctx context.Context, _ string) (*Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot := c.current.Load()
	if snapshot == nil {
		return nil, common.ErrUnavailable
	}
	return snapshot, nil
}

type collectionBinding struct {
	metadata   common.Collection
	features   *features.Service
	parseQuery func(common.Query) (features.Query, error)
	portrayal  *maps.Service
	coverage   *coverages.Service
	tiles      map[string]tileBinding
}

type gridBinding struct {
	grid *tiles.Grid
	crs  string
}

type tileBinding struct {
	service tiles.Service
	grid    *tiles.Grid
	limits  map[string]tiles.Limit
}

type document struct {
	data  []byte
	media string
	etag  string
}

type explicitLandingPage struct {
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Links       []common.Link  `json:"links"`
	Extent      *common.Extent `json:"extent,omitempty"`
	CRS         []string       `json:"crs,omitempty"`
	StorageCRS  string         `json:"storageCrs,omitempty"`
}

type matrixSetItem struct {
	ID    string        `json:"id"`
	Links []common.Link `json:"links"`
}

func (s *Snapshot) documentWriter(budget *int, build func([]byte) document) func(string, any) error {
	return func(path string, value any) error {
		data, err := jsonutil.Marshal(value, *budget)
		if err != nil {
			return fmt.Errorf("encode %s: %w", path, err)
		}
		*budget -= len(data)
		// Provider descriptions shadow only individual collection documents.
		// Still validate and charge their bytes against the publication budget.
		if s.collectionPaging != nil && s.collectionPaging.Provider != nil {
			switch value.(type) {
			case common.Collection, explicitCollection:
				return nil
			}
		}
		s.documents[path] = build(data)
		return nil
	}
}

func jsonDocument(data []byte) document {
	hash := sha256.Sum256(data)
	return document{data: data, media: common.JSON, etag: `"` + hex.EncodeToString(hash[:]) + `"`}
}

// Discovery contains owned JSON documents for one authorized public catalog.
type Discovery struct {
	LandingPage []byte
	Conformance []byte
	OpenAPI     []byte
}

// EncodeDiscovery builds documents solely from the supplied bindings. Pass just
// the authorized group, page or single collection and its public BaseURL.
// No provider is called. Rebuild the documents when visibility changes.
func EncodeDiscovery(catalog Catalog) (Discovery, error) {
	s, err := NewSnapshot(catalog)
	if err != nil {
		return Discovery{}, err
	}
	return Discovery{LandingPage: s.documents["/"].data, Conformance: s.documents["/conformance"].data, OpenAPI: s.documents["/api"].data}, nil
}

func (s *Snapshot) prepareGrids(sets []tiles.MatrixSet, budget *int, add func(string, any) error) error {
	for _, set := range sets {
		if !common.ValidID(set.ID) {
			return fmt.Errorf("invalid matrix set id")
		}
		if _, ok := s.grids[set.ID]; ok {
			return fmt.Errorf("duplicate matrix set")
		}
		if err := jsonutil.CheckSize(set, *budget); err != nil {
			return err
		}
		grid, err := tiles.NewGrid(set)
		if err != nil {
			return err
		}
		s.grids[set.ID] = gridBinding{grid: grid, crs: set.CRS}
		if err := add("/tileMatrixSets/"+url.PathEscape(set.ID), grid.Definition()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Snapshot) prepareCollections(resources []Collection, budget *int, add func(string, any) error) ([]common.Collection, bool, bool, error) {
	var descriptions []common.Collection
	if s.collectionPaging == nil || s.collectionPaging.Provider == nil {
		descriptions = make([]common.Collection, 0, len(resources))
	}
	hasFeatures, hasTiles := false, false
	for _, resource := range resources {
		binding, err := s.prepareCollection(resource, *budget, add)
		if err != nil {
			return nil, false, false, err
		}
		if descriptions != nil {
			descriptions = append(descriptions, binding.metadata)
		} else {
			// The directory supplies descriptions. Only the registered ID and
			// capability links are needed after publication and budget checks.
			binding.metadata = common.Collection{ID: binding.metadata.ID, Links: binding.metadata.Links}
		}
		s.collections[binding.metadata.ID] = binding
		hasFeatures = hasFeatures || binding.features != nil
		hasTiles = hasTiles || len(binding.tiles) > 0
	}
	slices.SortFunc(descriptions, func(a, b common.Collection) int { return strings.Compare(a.ID, b.ID) })
	return descriptions, hasFeatures, hasTiles, nil
}

func (s *Snapshot) prepareCollection(resource Collection, budget int, add func(string, any) error) (collectionBinding, error) {
	if err := checkCollection(resource.Metadata); err != nil {
		return collectionBinding{}, err
	}
	metadata, err := copyMetadata(resource.Metadata, budget)
	if err != nil {
		return collectionBinding{}, err
	}
	if _, ok := s.collections[metadata.ID]; ok {
		return collectionBinding{}, fmt.Errorf("duplicate collection id")
	}
	path := "/collections/" + url.PathEscape(metadata.ID)
	metadata.Links = appendCollectionLinks(metadata.Links, s.baseURL, path)
	binding := collectionBinding{}
	if resource.Features != nil {
		service := *resource.Features
		if service.Reader == nil {
			return collectionBinding{}, fmt.Errorf("feature reader is required")
		}
		if err := jsonutil.CheckSize(service.Options, budget); err != nil {
			return collectionBinding{}, err
		}
		binding.parseQuery, err = service.Options.PrepareQuery()
		if err != nil {
			return collectionBinding{}, err
		}
		service.Options = service.Options.Defaults()
		binding.features = &service
		if err := prepareFeatureCRS(&metadata, service.Options); err != nil {
			return collectionBinding{}, err
		}
		metadata.ItemType = "feature"
		metadata.Links = append(metadata.Links, collectionItemsLink(s.baseURL, path))
		if service.Options.Filter != nil {
			queryablesPath := path + "/queryables"
			schema, err := service.Options.Filter.Schema(s.baseURL+queryablesPath, metadata.Title, metadata.Description)
			if err != nil {
				return collectionBinding{}, err
			}
			if err := add(queryablesPath, schema); err != nil {
				return collectionBinding{}, err
			}
			// The prepared parser owns the field types. The document owns the annotations.
			service.Options.Filter.Queryables = nil
			doc := s.documents[queryablesPath]
			doc.media = "application/schema+json"
			s.documents[queryablesPath] = doc
			metadata.Links = append(metadata.Links, s.link(queryablesPath, "http://www.opengis.net/def/rel/ogc/1.0/queryables", doc.media))
		}
	}
	if resource.Map != nil {
		service, err := resource.Map.Prepare()
		if err != nil {
			return collectionBinding{}, err
		}
		binding.portrayal = &service
		if len(metadata.CRS) == 0 {
			if resource.Features == nil {
				metadata.CRS = slices.Clone(service.CRS)
			} else {
				// A legacy feature service still has the Part 1 geographic
				// default, not the map renderer's additional coordinate systems.
				metadata.CRS = []string{common.CRS84}
			}
		}
		if metadata.StorageCRS == "" && service.DefaultCRS != common.CRS84 && resource.Features == nil {
			metadata.StorageCRS = service.DefaultCRS
		}
		for _, format := range service.Formats {
			metadata.Links = append(metadata.Links, s.link(path+"/map", "http://www.opengis.net/def/rel/ogc/1.0/map", format))
		}
	}
	if resource.Coverage != nil {
		if len(resource.Coverage.DomainSet) > budget || len(resource.Coverage.RangeType) > budget-len(resource.Coverage.DomainSet) {
			return collectionBinding{}, jsonutil.ErrTooLarge
		}
		service, err := resource.Coverage.Prepare()
		if err != nil {
			return collectionBinding{}, err
		}
		for _, name := range []string{"domainset", "rangetype"} {
			value := service.DomainSet
			if name == "rangetype" {
				value = service.RangeType
			}
			if len(value) == 0 {
				continue
			}
			resourcePath := path + "/coverage/" + name
			if err := add(resourcePath, value); err != nil {
				return collectionBinding{}, err
			}
			metadata.Links = append(metadata.Links, s.link(resourcePath, "http://www.opengis.net/def/rel/ogc/1.0/coverage-"+name, common.JSON))
		}
		for _, format := range service.Formats {
			metadata.Links = append(metadata.Links, s.link(path+"/coverage?f="+url.QueryEscape(format), "http://www.opengis.net/def/rel/ogc/1.0/coverage", format))
		}
		if len(service.Schema) > 0 {
			if err := add(path+"/schema", service.Schema); err != nil {
				return collectionBinding{}, err
			}
			doc := s.documents[path+"/schema"]
			doc.media = "application/schema+json"
			s.documents[path+"/schema"] = doc
			metadata.Links = append(metadata.Links, s.link(path+"/schema", "http://www.opengis.net/def/rel/ogc/1.0/schema", doc.media))
		}
		// Only the snapshot owns these encoded documents. The public Prepare
		// result keeps its independent copies of the caller's original JSON.
		service.DomainSet = s.documents[path+"/coverage/domainset"].data
		service.RangeType = s.documents[path+"/coverage/rangetype"].data
		service.Schema = s.documents[path+"/schema"].data
		binding.coverage = &service
	}
	binding.tiles, err = s.prepareTiles(resource.Tiles, path, &metadata, add)
	if err != nil {
		return collectionBinding{}, err
	}
	binding.metadata = metadata
	if err := add(path, (CollectionDocumentOptions{PreserveEmptyText: s.preserveEmptyText}).collectionDocument(metadata)); err != nil {
		return collectionBinding{}, err
	}
	return binding, nil
}

func (s *Snapshot) prepareTiles(services []tiles.Service, path string, metadata *common.Collection, add func(string, any) error) (map[string]tileBinding, error) {
	bindings := make(map[string]tileBinding, len(services))
	tileDescriptions := make([]tiles.TileSet, 0, len(services))
	for _, service := range services {
		matrix, ok := s.grids[service.MatrixSetID]
		if !ok || service.Reader == nil || len(service.Formats) == 0 {
			return nil, fmt.Errorf("invalid tile service")
		}
		if _, ok := bindings[service.MatrixSetID]; ok {
			return nil, fmt.Errorf("duplicate collection tileset")
		}
		if !slices.Contains([]string{"vector", "map", "coverage"}, service.DataType) {
			return nil, fmt.Errorf("invalid tileset dataType")
		}
		if err := owscore.ValidateFormats(service.Formats); err != nil {
			return nil, err
		}
		service.Formats = slices.Clone(service.Formats)
		limits, err := matrix.grid.CheckLimits(service.Limits)
		if err != nil {
			return nil, err
		}
		tilePath := path + "/tiles/" + url.PathEscape(service.MatrixSetID)
		descriptor := tiles.TileSet{DataType: service.DataType, CRS: matrix.crs, MatrixSetURI: s.baseURL + "/tileMatrixSets/" + url.PathEscape(service.MatrixSetID), Limits: service.Limits,
			Links: []common.Link{s.link(tilePath, "self", common.JSON), s.link("/tileMatrixSets/"+url.PathEscape(service.MatrixSetID), "http://www.opengis.net/def/rel/ogc/1.0/tiling-scheme", common.JSON)}}
		for _, format := range service.Formats {
			link := s.link(tilePath+"/{tileMatrix}/{tileRow}/{tileCol}?f="+url.QueryEscape(format), "item", format)
			link.Templated = true
			descriptor.Links = append(descriptor.Links, link)
		}
		if err := add(tilePath, descriptor); err != nil {
			return nil, err
		}
		// Descriptions preserve input order. Tile requests use the validated index.
		service.Limits = nil
		bindings[service.MatrixSetID] = tileBinding{service: service, grid: matrix.grid, limits: limits}
		tileDescriptions = append(tileDescriptions, descriptor)
	}
	if len(services) > 0 {
		slices.SortFunc(tileDescriptions, func(a, b tiles.TileSet) int { return strings.Compare(a.MatrixSetURI, b.MatrixSetURI) })
		if err := add(path+"/tiles", struct {
			TileSets []tiles.TileSet `json:"tilesets"`
			Links    []common.Link   `json:"links"`
		}{tileDescriptions, []common.Link{s.link(path+"/tiles", "self", common.JSON)}}); err != nil {
			return nil, err
		}
		types := make(map[string]bool)
		for _, service := range services {
			types[service.DataType] = true
		}
		for _, dataType := range []string{"vector", "map", "coverage"} {
			if types[dataType] {
				metadata.Links = append(metadata.Links, s.link(path+"/tiles", "http://www.opengis.net/def/rel/ogc/1.0/tilesets-"+dataType, common.JSON))
			}
		}
	}
	return bindings, nil
}

func (s *Snapshot) encodeDiscovery(title, description string, descriptions []common.Collection, hasFeatures, hasTiles bool, classes []string, add func(string, any) error) error {
	conformance := []string{
		"http://www.opengis.net/spec/ogcapi-common-1/1.0/conf/core",
		"http://www.opengis.net/spec/ogcapi-common-1/1.0/conf/landing-page",
		"http://www.opengis.net/spec/ogcapi-common-1/1.0/conf/json",
	}
	if hasFeatures {
		conformance = append(conformance, "http://www.opengis.net/spec/ogcapi-features-1/1.0/conf/core", "http://www.opengis.net/spec/ogcapi-features-1/1.0/conf/geojson")
	}
	if hasTiles {
		conformance = append(conformance, "http://www.opengis.net/spec/ogcapi-tiles-1/1.0/conf/core", "http://www.opengis.net/spec/ogcapi-tiles-1/1.0/conf/tileset", "http://www.opengis.net/spec/ogcapi-tiles-1/1.0/conf/tilesets-list", "http://www.opengis.net/spec/ogcapi-tiles-1/1.0/conf/geodata-tilesets")
	}
	// Part 3 filtering and CQL2 classes include backend evaluation semantics.
	// Enabling a parser is not evidence of server conformance: these remain
	// explicit deployment assertions through Catalog.ConformsTo.
	// Full Processes conformance is a deployment assertion: the external validator,
	// executor and job service must satisfy the declared schemas and lifecycle semantics.
	// Route presence alone is not sufficient to advertise every conformance class.
	conformance = append(conformance, classes...)
	slices.Sort(conformance)
	conformance = slices.Compact(conformance)
	root := common.LandingPage{Title: title, Description: description, Links: []common.Link{
		s.link("/", "self", common.JSON), s.link("/api", "service-desc", openAPIMediaType),
		s.link("/conformance", "conformance", common.JSON),
		s.link("/conformance", conformanceRel, common.JSON), s.link("/collections", "data", common.JSON)}}
	if len(s.grids) > 0 {
		root.Links = append(root.Links, s.link("/tileMatrixSets", "http://www.opengis.net/def/rel/ogc/1.0/tiling-schemes", common.JSON))
	}
	if len(s.processes) > 0 {
		root.Links = append(root.Links, s.link("/processes", "http://www.opengis.net/def/rel/ogc/1.0/processes", common.JSON))
	}
	if s.portrayal != nil {
		root.Extent = &common.Extent{Spatial: &common.SpatialExtent{CRS: common.CRS84, BBox: [][]float64{slices.Clone(s.portrayal.DefaultBBox)}}}
		root.CRS = slices.Clone(s.portrayal.CRS)
		if s.portrayal.DefaultCRS != common.CRS84 {
			root.StorageCRS = s.portrayal.DefaultCRS
		}
		for _, format := range s.portrayal.Formats {
			root.Links = append(root.Links, s.link("/map", "http://www.opengis.net/def/rel/ogc/1.0/map", format))
		}
	}
	var landing any = root
	if s.preserveEmptyText {
		landing = explicitLandingPage(root)
	}
	if err := add("/", landing); err != nil {
		return err
	}
	if err := add("/conformance", common.Conformance{ConformsTo: conformance}); err != nil {
		return err
	}
	if s.collectionPaging == nil {
		if err := add("/collections", struct {
			Collections any           `json:"collections"`
			Links       []common.Link `json:"links"`
		}{(CollectionDocumentOptions{PreserveEmptyText: s.preserveEmptyText}).collectionDocuments(descriptions), []common.Link{s.link("/collections", "self", common.JSON)}}); err != nil {
			return err
		}
	}
	if len(s.grids) > 0 {
		ids := make([]string, 0, len(s.grids))
		for id := range s.grids {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		items := make([]matrixSetItem, 0, len(ids))
		for _, id := range ids {
			items = append(items, matrixSetItem{ID: id, Links: []common.Link{s.link("/tileMatrixSets/"+url.PathEscape(id), "self", common.JSON)}})
		}
		if err := add("/tileMatrixSets", struct {
			Sets []matrixSetItem `json:"tileMatrixSets"`
		}{items}); err != nil {
			return err
		}
	}
	if err := add("/api", s.openAPI(title, description)); err != nil {
		return err
	}
	doc := s.documents["/api"]
	doc.media = openAPIMediaType
	s.documents["/api"] = doc
	return nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" || strings.ContainsAny(raw, "\r\n\x00") {
		return nil, fmt.Errorf("API base URL must be a trusted absolute HTTP(S) URL without query, credentials or fragment")
	}
	return endpoint, nil
}

func publicDocumentBaseURL(raw string, budget int) (string, error) {
	if len(raw) > budget {
		return "", jsonutil.ErrTooLarge
	}
	endpoint, err := parseBaseURL(raw)
	if err != nil {
		return "", err
	}
	if endpoint.Hostname() == "" || strings.Contains(raw, "#") {
		return "", fmt.Errorf("API base URL must be a trusted absolute HTTP(S) URL without query, credentials or fragment")
	}
	return strings.TrimSuffix(endpoint.String(), "/"), nil
}

func checkCollection(info common.Collection) error {
	if !common.ValidID(info.ID) {
		return fmt.Errorf("invalid collection id")
	}
	if info.Extent != nil && info.Extent.Spatial != nil {
		extent := info.Extent.Spatial
		if len(extent.BBox) == 0 {
			return fmt.Errorf("empty spatial extent")
		}
		for _, bbox := range extent.BBox {
			var err error
			if crs, known := common.CRSByURI(extent.CRS); known {
				// In particular, explicit CRS84h retains geographic longitude
				// wrapping while still checking its latitude, height and 3D shape.
				err = crs.ValidateBBox(bbox)
			} else {
				err = common.ValidateBBox(bbox, extent.CRS == "")
			}
			if err != nil {
				return fmt.Errorf("collection extent: %w", err)
			}
		}
	}
	return nil
}

func copyMetadata(input common.Collection, maxBytes int) (common.Collection, error) {
	var out common.Collection
	data, err := jsonutil.Marshal(input, maxBytes)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}

func (s *Snapshot) link(path, rel, media string) common.Link {
	return common.Link{Href: s.baseURL + path, Rel: rel, Type: media}
}
