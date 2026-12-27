package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/response"
)

// CollectionQuery is a bounded, normalized directory page request. Offset is a
// provider position, not a database/keyset token or an authorization credential.
type CollectionQuery struct {
	Limit  uint64
	Offset uint64
}

// CollectionPage contains only authorized public metadata. NextOffset explicitly
// continues the scan, including after an empty permission-filtered page. It must
// advance; nil means terminal. PreviousOffset, when supplied, must go backwards.
// NumberMatched is optional and counts visible collections, never hidden rows.
// Returned metadata/position pointers transfer ownership; retain no mutable aliases.
type CollectionPage struct {
	Collections    []common.Collection
	NextOffset     *uint64
	PreviousOffset *uint64
	NumberMatched  *uint64
}

// CollectionMetadataProvider reads a page or one description without listing the
// whole directory. Scope is trusted host context and must never be put in links.
// By default, IDs and capabilities remain registered in the Snapshot independently of
// page contents. The provider must belong to that same immutable visibility view.
// Rich descriptions can be loaded lazily: registration requires only IDs and
// capability bindings. Catalog.ResolveCollection replaces this registration requirement.
// Implementations honor cancellation and protect shared state. Across requests,
// ordering/data may change; the protocol does not promise a database snapshot.
type CollectionMetadataProvider interface {
	Collections(context.Context, string, CollectionQuery) (CollectionPage, error)
	Collection(context.Context, string, string) (common.Collection, error)
}

// CollectionPaging opts into bounded limit/offset directory responses. Zero
// limits select 10/1000. Unlike feature limits, overlarge directory limits are
// rejected unless ClampLimit is set. Nil Provider pages the already-published static metadata without I/O.
// A non-nil Provider reads only the requested page/description; it cannot expand
// the Snapshot's route/authorization set. Catalog.ResolveCollection separately opts into dynamic bindings.
type CollectionPaging struct {
	DefaultLimit uint64
	MaxLimit     uint64
	Provider     CollectionMetadataProvider
	// ClampLimit truncates positive directory limits above MaxLimit.
	ClampLimit bool
}

// CollectionDocumentOptions configures a standalone collection description or page.
// BaseURL is the trusted public HTTP(S) API prefix. Zero Limits use the same
// document and link budgets as Engine. OmitLinks removes relations from
// standalone collections, pages, and page members. PreserveEmptyText emits
// empty title and description strings. OmitTitle and OmitDescription take
// precedence.
type CollectionDocumentOptions struct {
	BaseURL           string
	Limits            Limits
	OmitLinks         []string
	PreserveEmptyText bool
	OmitTitle         bool
	OmitDescription   bool
	// PageFormat is an optional f value for JSON directory links.
	PageFormat         string
	OmitNumberMatched  bool
	OmitNumberReturned bool
}

// EncodeCollection encodes one authorized collection as owned JSON bytes.
// The encoder sets self and parent links from BaseURL and adds an items link
// for ItemType "feature". It preserves other trusted public metadata links.
// The input must remain stable for the duration of the call.
func EncodeCollection(metadata common.Collection, options CollectionDocumentOptions) ([]byte, error) {
	options, err := options.prepare()
	if err != nil {
		return nil, err
	}
	metadata, err = options.publicCollection(metadata, options.Limits.MaxDocumentBytes)
	if err != nil {
		return nil, err
	}
	return jsonutil.Marshal(options.collectionDocument(metadata), options.Limits.MaxDocumentBytes)
}

// EncodeCollectionPage encodes an authorized offset page as owned JSON bytes.
// An empty page has an empty collections array and may have a next link.
// Query has a positive Limit. NextOffset must advance and PreviousOffset
// must go backwards. The encoder borrows metadata and positions only for
// the duration of the call.
func EncodeCollectionPage(page CollectionPage, query CollectionQuery, options CollectionDocumentOptions) ([]byte, error) {
	options, err := options.prepare()
	if err != nil {
		return nil, err
	}
	if !page.validFor(query) {
		return nil, errors.New("invalid collection page metadata")
	}
	if len(options.PageFormat) > min(options.Limits.MaxQueryBytes, options.Limits.MaxDocumentBytes) {
		return nil, jsonutil.ErrTooLarge
	}
	if _, err := common.Negotiate("", options.PageFormat, []string{common.JSON}); err != nil {
		return nil, err
	}
	if err := jsonutil.CheckSize(page.Collections, options.Limits.MaxDocumentBytes); err != nil {
		return nil, err
	}
	items := make([]common.Collection, 0, len(page.Collections))
	seen := make(map[string]bool, len(page.Collections))
	remaining := jsonutil.Budget(options.Limits.MaxDocumentBytes)
	for _, metadata := range page.Collections {
		if seen[metadata.ID] {
			return nil, errors.New("duplicate collection ID")
		}
		seen[metadata.ID] = true
		metadata, err := options.publicCollection(metadata, int(remaining))
		if err != nil {
			return nil, err
		}
		if err := remaining.Value(options.collectionDocument(metadata)); err != nil {
			return nil, err
		}
		items = append(items, metadata)
	}
	page.Collections = items
	body, err := options.pageDocument(page, query)
	if err != nil {
		return nil, err
	}
	return jsonutil.Marshal(body, options.Limits.MaxDocumentBytes)
}

func (p CollectionPaging) prepare() (CollectionPaging, error) {
	if p.DefaultLimit == 0 {
		p.DefaultLimit = 10
	}
	if p.MaxLimit == 0 {
		p.MaxLimit = 1000
	}
	if p.DefaultLimit > p.MaxLimit {
		return CollectionPaging{}, errors.New("directory default limit exceeds maximum")
	}
	return p, nil
}

func (e *Engine) collectionList(ctx context.Context, input Input, snapshot *Snapshot, values common.Query) (*response.Plan, string, error) {
	const operation = "collections.list"
	if input.Method != "GET" && input.Method != "HEAD" {
		return e.methodPlan(input.Accept, "GET, HEAD", operation)
	}
	if err := values.Only("f", "limit", "offset"); err != nil {
		return nil, operation, err
	}
	if _, err := e.negotiate(input.Accept, values["f"], []string{common.JSON}); err != nil {
		return nil, operation, err
	}
	policy := snapshot.collectionPaging
	var limit uint64
	var err error
	if policy.ClampLimit {
		limit, err = values.PageLimit(policy.DefaultLimit, policy.MaxLimit)
	} else {
		limit, err = values.Integer("limit", policy.DefaultLimit, 1, policy.MaxLimit)
	}
	if err != nil {
		return nil, operation, err
	}
	offset, err := values.Integer("offset", 0, 0, math.MaxUint64)
	if err != nil {
		return nil, operation, err
	}
	query := CollectionQuery{Limit: limit, Offset: offset}
	var page CollectionPage
	if policy.Provider != nil {
		page, err = policy.Provider.Collections(ctx, input.Scope, query)
		if err != nil {
			return nil, operation, err
		}
	} else {
		page = snapshot.staticCollectionPage(query)
	}
	if !page.validFor(query) || page.NumberMatched != nil && snapshot.resolve == nil && *page.NumberMatched > uint64(len(snapshot.collections)) {
		return nil, operation, errors.New("directory provider returned invalid page metadata")
	}
	if err := jsonutil.CheckSize(page.Collections, e.config.Limits.MaxDocumentBytes); err != nil {
		return nil, operation, err
	}
	if policy.Provider != nil {
		remaining := e.config.Limits.MaxDocumentBytes
		seen := make(map[string]bool, len(page.Collections))
		for i, metadata := range page.Collections {
			if seen[metadata.ID] {
				return nil, operation, errors.New("directory provider returned a duplicate collection")
			}
			seen[metadata.ID] = true
			if snapshot.resolve != nil {
				resolved, err := snapshot.resolveCollection(ctx, input.Scope, metadata.ID, remaining)
				if err != nil {
					return nil, operation, err
				}
				metadata = resolved.collections[metadata.ID].metadata
				remaining -= len(resolved.documents["/collections/"+url.PathEscape(metadata.ID)].data)
			} else {
				metadata, err = snapshot.pageMetadata(metadata, e.config.Limits.MaxDocumentBytes)
				if err != nil {
					return nil, operation, invalidProviderResult(err)
				}
			}
			page.Collections[i] = metadata
		}
	}
	options := CollectionDocumentOptions{
		BaseURL: snapshot.baseURL, Limits: e.config.Limits, PreserveEmptyText: snapshot.preserveEmptyText, PageFormat: values["f"],
	}
	body, err := options.pageDocument(page, query)
	if err != nil {
		return nil, operation, err
	}
	plan, err := e.scopedMetadata(input, values, body)
	return plan, operation, err
}

func (e *Engine) collectionDescription(ctx context.Context, input Input, snapshot *Snapshot, id string, values common.Query) (*response.Plan, string, error) {
	const operation = "collections.description"
	if _, ok := snapshot.collections[id]; !ok {
		return nil, operation, common.ErrNotFound
	}
	if input.Method != "GET" && input.Method != "HEAD" {
		return e.methodPlan(input.Accept, "GET, HEAD", operation)
	}
	if err := values.Only("f"); err != nil {
		return nil, operation, err
	}
	if _, err := e.negotiate(input.Accept, values["f"], []string{common.JSON}); err != nil {
		return nil, operation, err
	}
	metadata, err := snapshot.collectionPaging.Provider.Collection(ctx, input.Scope, id)
	if err != nil {
		return nil, operation, err
	}
	if metadata.ID != id {
		return nil, operation, errors.New("directory provider returned a different collection")
	}
	metadata, err = snapshot.pageMetadata(metadata, e.config.Limits.MaxDocumentBytes)
	if err != nil {
		return nil, operation, invalidProviderResult(err)
	}
	options := CollectionDocumentOptions{PreserveEmptyText: snapshot.preserveEmptyText}
	plan, err := e.scopedMetadata(input, values, options.collectionDocument(metadata))
	return plan, operation, err
}

func (s *Snapshot) staticCollectionPage(query CollectionQuery) CollectionPage {
	total := uint64(len(s.collectionDescriptions))
	page := CollectionPage{Collections: []common.Collection{}, NumberMatched: &total}
	if query.Offset < total {
		end := query.Offset + min(query.Limit, total-query.Offset)
		page.Collections = s.collectionDescriptions[query.Offset:end]
		if end < total {
			page.NextOffset = &end
		}
	}
	if query.Offset > 0 {
		previous := query.Offset - min(query.Offset, query.Limit)
		page.PreviousOffset = &previous
	}
	return page
}

func (s *Snapshot) pageMetadata(metadata common.Collection, budget int) (common.Collection, error) {
	binding, ok := s.collections[metadata.ID]
	if !ok {
		return common.Collection{}, errors.New("directory provider returned an unpublished collection")
	}
	if err := checkCollection(metadata); err != nil {
		return common.Collection{}, err
	}
	metadata, err := copyMetadata(metadata, budget)
	if err != nil {
		return common.Collection{}, err
	}
	if binding.features != nil {
		if err := prepareFeatureCRS(&metadata, binding.features.Options); err != nil {
			return common.Collection{}, err
		}
		metadata.ItemType = "feature"
	}
	// Routing/capability links come from the same authorized snapshot, not the
	// current list page. Public non-routing metadata links can supplement them.
	generated := make(map[string]bool)
	for _, link := range binding.metadata.Links {
		generated[link.Rel] = true
	}
	links := make([]common.Link, 0, len(metadata.Links)+len(binding.metadata.Links))
	for _, link := range metadata.Links {
		if !generated[link.Rel] && link.Rel != "items" && link.Rel != "self" && link.Rel != "parent" && !strings.HasPrefix(link.Rel, "http://www.opengis.net/def/rel/ogc/1.0/") {
			links = append(links, link)
		}
	}
	metadata.Links = append(links, binding.metadata.Links...)
	return metadata, nil
}

func (e *Engine) scopedMetadata(input Input, values common.Query, value any) (*response.Plan, error) {
	data, err := jsonutil.Marshal(value, e.config.Limits.MaxDocumentBytes)
	if err != nil {
		return nil, err
	}
	payload := response.Bytes(common.JSON, data)
	payload.Cache.ETag = scopedETag(input, values, data)
	payload.Cache.CacheControl = "private, no-cache"
	return response.New(200, payload), nil
}

func scopedETag(input Input, values common.Query, data []byte) string {
	parameters := url.Values{}
	for key, value := range values {
		parameters.Set(key, value)
	}
	hash := sha256.New()
	for _, part := range [][]byte{[]byte(input.Scope), []byte(input.EscapedPath), []byte(parameters.Encode()), data} {
		_, _ = hash.Write([]byte(strconv.Itoa(len(part)) + ":"))
		_, _ = hash.Write(part)
	}
	return `"` + hex.EncodeToString(hash.Sum(nil)) + `"`
}

type collectionPageDocument struct {
	Collections    any           `json:"collections"`
	Links          []common.Link `json:"links"`
	NumberMatched  *uint64       `json:"numberMatched,omitempty"`
	NumberReturned any           `json:"numberReturned,omitempty"`
}

type explicitCollection struct {
	ID                        string         `json:"id"`
	Title                     *string        `json:"title,omitempty"`
	Description               *string        `json:"description,omitempty"`
	Links                     []common.Link  `json:"links"`
	Extent                    *common.Extent `json:"extent,omitempty"`
	ItemType                  string         `json:"itemType,omitempty"`
	CRS                       []string       `json:"crs,omitempty"`
	StorageCRS                string         `json:"storageCrs,omitempty"`
	StorageCRSCoordinateEpoch *float64       `json:"storageCrsCoordinateEpoch,omitempty"`
}

func (o CollectionDocumentOptions) prepare() (CollectionDocumentOptions, error) {
	o.Limits = o.Limits.Defaults()
	if o.Limits.MaxDocumentBytes < 1 || o.Limits.MaxQueryBytes < 1 || o.Limits.MaxParameters < 1 {
		return CollectionDocumentOptions{}, errors.New("collection document limits must be positive")
	}
	baseURL, err := publicDocumentBaseURL(o.BaseURL, o.Limits.MaxDocumentBytes)
	if err != nil {
		return CollectionDocumentOptions{}, err
	}
	o.BaseURL = baseURL
	return o, nil
}

func (o CollectionDocumentOptions) publicCollection(metadata common.Collection, budget int) (common.Collection, error) {
	if err := jsonutil.CheckSize(metadata, budget); err != nil {
		return common.Collection{}, err
	}
	if err := checkCollection(metadata); err != nil {
		return common.Collection{}, err
	}
	path := "/collections/" + url.PathEscape(metadata.ID)
	links := make([]common.Link, 0, len(metadata.Links)+3)
	for _, link := range metadata.Links {
		switch link.Rel {
		case "self", "parent", "items":
			continue
		}
		links = append(links, link)
	}
	links = appendCollectionLinks(links, o.BaseURL, path)
	if metadata.ItemType == "feature" {
		links = append(links, collectionItemsLink(o.BaseURL, path))
	}
	metadata.Links = slices.DeleteFunc(links, func(link common.Link) bool { return slices.Contains(o.OmitLinks, link.Rel) })
	return metadata, nil
}

func appendCollectionLinks(links []common.Link, baseURL, path string) []common.Link {
	return append(links,
		common.Link{Href: baseURL + path, Rel: "self", Type: common.JSON},
		common.Link{Href: baseURL + "/collections", Rel: "parent", Type: common.JSON},
	)
}

func collectionItemsLink(baseURL, path string) common.Link {
	return common.Link{Href: baseURL + path + "/items", Rel: "items", Type: common.GeoJSON}
}

func (p CollectionPage) validFor(query CollectionQuery) bool {
	count := uint64(len(p.Collections))
	return query.Limit > 0 && count <= query.Limit &&
		(p.NextOffset == nil || *p.NextOffset > query.Offset) &&
		(p.PreviousOffset == nil || *p.PreviousOffset < query.Offset) &&
		(p.NumberMatched == nil || *p.NumberMatched >= count)
}

func (o CollectionDocumentOptions) pageDocument(page CollectionPage, query CollectionQuery) (collectionPageDocument, error) {
	parameters := url.Values{}
	if o.PageFormat != "" {
		parameters.Set("f", o.PageFormat)
	}
	parameters.Set("limit", strconv.FormatUint(query.Limit, 10))

	links := make([]common.Link, 0, 3)
	endpoint := o.BaseURL + "/collections"
	parameters.Set("offset", "")
	for _, p := range []struct {
		rel    string
		offset *uint64
	}{
		{"self", &query.Offset}, {"next", page.NextOffset}, {"prev", page.PreviousOffset},
	} {
		if p.offset == nil || slices.Contains(o.OmitLinks, p.rel) {
			continue
		}
		parameters["offset"][0] = strconv.FormatUint(*p.offset, 10)
		link, err := o.Limits.pageLink(endpoint, p.rel, common.JSON, parameters)
		if err != nil {
			return collectionPageDocument{}, err
		}
		links = append(links, link)
	}
	if page.Collections == nil {
		page.Collections = []common.Collection{}
	}
	body := collectionPageDocument{Collections: o.collectionDocuments(page.Collections), Links: links}
	if !o.OmitNumberMatched {
		body.NumberMatched = page.NumberMatched
	}
	if !o.OmitNumberReturned {
		body.NumberReturned = uint64(len(page.Collections))
	}
	return body, nil
}

func (o CollectionDocumentOptions) collectionDocument(c common.Collection) any {
	if !o.PreserveEmptyText && !o.OmitTitle && !o.OmitDescription {
		return c
	}
	return o.explicitCollection(c)
}

func (o CollectionDocumentOptions) collectionDocuments(items []common.Collection) any {
	if !o.PreserveEmptyText && !o.OmitTitle && !o.OmitDescription {
		return items
	}
	out := make([]explicitCollection, len(items))
	for i, c := range items {
		out[i] = o.explicitCollection(c)
	}
	return out
}

func (o CollectionDocumentOptions) explicitCollection(c common.Collection) explicitCollection {
	out := explicitCollection{
		ID: c.ID, Links: c.Links, Extent: c.Extent, ItemType: c.ItemType, CRS: c.CRS,
		StorageCRS: c.StorageCRS, StorageCRSCoordinateEpoch: c.StorageCRSCoordinateEpoch,
	}
	if !o.OmitTitle && (c.Title != "" || o.PreserveEmptyText) {
		out.Title = &c.Title
	}
	if !o.OmitDescription && (c.Description != "" || o.PreserveEmptyText) {
		out.Description = &c.Description
	}
	return out
}

func (s *Snapshot) resolveCollection(ctx context.Context, scope, id string, budget int) (*Snapshot, error) {
	if !common.ValidID(id) {
		return nil, errors.New("directory returned an invalid ID")
	}
	resource, err := s.resolve(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	if resource.Metadata.ID != id {
		return nil, errors.New("resolver returned a different collection")
	}
	resource.Metadata.Links = nil
	view := &Snapshot{baseURL: s.baseURL, basePath: s.basePath, grids: s.grids, preserveEmptyText: s.preserveEmptyText, metadataCacheControl: "private, no-cache", documents: make(map[string]document)}
	// The response path hashes only the requested document, including its scope.
	add := view.documentWriter(&budget, func(data []byte) document { return document{data: data, media: common.JSON} })
	binding, err := view.prepareCollection(resource, budget, add)
	if err != nil {
		return nil, invalidProviderResult(err)
	}
	view.collections = map[string]collectionBinding{id: binding}
	return view, nil
}
