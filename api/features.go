package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
	"github.com/mapseekai/ogc-api/response"
)

func (e *Engine) featureResponse(ctx context.Context, snapshot *Snapshot, collection collectionBinding, parts []string, values common.Query) (plan *response.Plan, operation string, resultErr error) {
	operation = "features.items"
	request := features.Request{CollectionID: strings.Clone(parts[1])}
	if len(parts) == 4 {
		operation = "features.item"
		// Publication validated the full policy. An item has no collection filters.
		query, err := features.ParseItemQuery(values, features.Options{CRS: collection.features.Options.CRS})
		if err != nil {
			return nil, operation, err
		}
		request.Query = query
		request.ItemID = strings.Clone(parts[3])
		feature, err := collection.features.Reader.Item(ctx, request)
		if err != nil {
			return nil, operation, err
		}
		if collection.features.Options.CRS != nil && feature.CRS != query.OutputCRS {
			return nil, operation, errors.New("feature reader did not acknowledge the actual requested output CRS")
		}
		if len(feature.Links) > e.config.Limits.MaxFeatureBytes/len(`{"href":"","rel":""}`) {
			return nil, operation, features.ErrFeatureTooLarge
		}
		self, err := e.config.Limits.featureSelfLink(snapshot, parts, values)
		if err != nil {
			return nil, operation, err
		}
		feature.Links = append(feature.Links, self, snapshot.link(canonicalPath(parts[:2]), "collection", common.JSON))
		data, err := features.EncodeFeature(feature, e.config.Limits.MaxFeatureBytes)
		if err != nil {
			return nil, operation, invalidProviderResult(err)
		}
		plan = response.New(200, response.Bytes(common.GeoJSON, data))
		if collection.features.Options.CRS != nil {
			plan.Headers["Content-Crs"] = "<" + feature.CRS.URI + ">"
		}
		return plan, operation, nil
	}
	query, err := features.ParseQuery(values, collection.features.Options)
	if err != nil {
		return nil, operation, err
	}
	request.Query = query
	page, err := collection.features.Reader.Items(ctx, request)
	transferred := false
	defer func() {
		if !transferred {
			if closeErr := page.Close(); closeErr != nil {
				// Cleanup contributes diagnostics but must not change the public failure.
				public := *common.PublicError(resultErr)
				public.Cause = errors.Join(resultErr, closeErr)
				resultErr = &public
			}
		}
	}()
	if err != nil {
		return nil, operation, err
	}
	if collection.features.Options.CRS != nil && page.CRS != query.OutputCRS {
		return nil, operation, errors.New("feature reader did not acknowledge the actual requested output CRS")
	}
	if query.Offset != nil {
		if page.NextCursor != "" || page.NextOffset != nil && *page.NextOffset <= *query.Offset {
			return nil, operation, errors.New("feature reader returned an invalid offset continuation")
		}
		if page.NextOffset != nil && page.NumberMatched != nil && *page.NextOffset >= *page.NumberMatched {
			return nil, operation, errors.New("feature reader offset continuation exceeds matched features")
		}
	} else if page.NextOffset != nil {
		return nil, operation, errors.New("feature reader returned offset continuation for a cursor request")
	}

	base := snapshot.baseURL + canonicalPath(parts)
	params := make(url.Values, len(values))
	for key, value := range values {
		params.Set(key, value)
	}
	self, err := e.config.Limits.pageLink(base, "self", common.GeoJSON, params)
	if err != nil {
		return nil, operation, err
	}
	links := []common.Link{self, snapshot.link(canonicalPath(parts[:2]), "collection", common.JSON)}
	if collection.features.Options.Filter != nil {
		links = append(links, snapshot.link(canonicalPath(parts[:2])+"/queryables", "http://www.opengis.net/def/rel/ogc/1.0/queryables", "application/schema+json"))
	}
	if query.Offset != nil && *query.Offset > 0 {
		params.Set("offset", strconv.FormatUint(*query.Offset-min(*query.Offset, query.Limit), 10))
		prev, err := e.config.Limits.pageLink(base, "prev", common.GeoJSON, params)
		if err != nil {
			return nil, operation, err
		}
		links = append(links, prev)
	}
	if page.NextCursor != "" || page.NextOffset != nil {
		if page.NextOffset != nil {
			params.Set("offset", strconv.FormatUint(*page.NextOffset, 10))
		} else {
			params.Set("cursor", page.NextCursor)
		}
		next, err := e.config.Limits.pageLink(base, "next", common.GeoJSON, params)
		if err != nil {
			return nil, operation, err
		}
		links = append(links, next)
	}
	payload, err := features.Stream(ctx, page, links, query.Limit, e.config.Limits.MaxFeatureBytes)
	if err != nil {
		return nil, operation, err
	}
	transferred = true
	plan, err = payloadPlan(payload, common.GeoJSON)
	if err == nil && collection.features.Options.CRS != nil {
		plan.Headers["Content-Crs"] = "<" + page.CRS.URI + ">"
	}
	if err == nil && collection.features.Options.Filter != nil {
		link := snapshot.link(canonicalPath(parts[:2])+"/queryables", "http://www.opengis.net/def/rel/ogc/1.0/queryables", "application/schema+json")
		plan.Headers["Link"] = "<" + link.Href + ">; rel=\"" + link.Rel + "\"; type=\"" + link.Type + "\""
	}
	return plan, operation, err
}

func (l Limits) featureSelfLink(snapshot *Snapshot, parts []string, values common.Query) (common.Link, error) {
	encoded := make(url.Values, len(values))
	for name, value := range values {
		encoded.Set(name, value)
	}
	return l.pageLink(snapshot.baseURL+canonicalPath(parts), "self", common.GeoJSON, encoded)
}

func prepareFeatureCRS(metadata *common.Collection, options features.Options) error {
	if options.CRS == nil {
		if len(metadata.CRS) > 0 && (len(metadata.CRS) != 1 || metadata.CRS[0] != common.CRS84) {
			return fmt.Errorf("additional feature CRS metadata requires explicit Part 2 policy")
		}
		return nil
	}
	supported := make([]string, len(options.CRS.Supported))
	for i, crs := range options.CRS.Supported {
		supported[i] = crs.URI
	}
	if len(metadata.CRS) > 0 {
		if len(metadata.CRS) != len(supported) {
			return fmt.Errorf("feature CRS metadata differs from the reader policy")
		}
		for i, uri := range metadata.CRS {
			if !slices.Contains(supported, uri) || slices.Contains(metadata.CRS[:i], uri) {
				return fmt.Errorf("feature CRS metadata differs from the reader policy")
			}
		}
	}
	// Use fully expanded per-collection lists. No JSON-pointer inheritance is
	// advertised, so collection and collections resources remain self-contained.
	metadata.CRS = supported
	if metadata.StorageCRS != "" && !slices.Contains(supported, metadata.StorageCRS) {
		return fmt.Errorf("feature storage CRS must be a supported collection CRS")
	}
	if epoch := metadata.StorageCRSCoordinateEpoch; epoch != nil {
		if metadata.StorageCRS == "" || math.IsNaN(*epoch) || math.IsInf(*epoch, 0) {
			return fmt.Errorf("feature storage coordinate epoch requires a storage CRS and finite decimal year")
		}
	}
	if metadata.Extent != nil && metadata.Extent.Spatial != nil {
		extent := metadata.Extent.Spatial
		for _, bbox := range extent.BBox {
			uri := extent.CRS
			if uri == "" {
				uri = common.CRS84
				if len(bbox) == 6 {
					uri = common.CRS84h
				}
			}
			if uri != common.CRS84 && uri != common.CRS84h {
				return fmt.Errorf("feature discovery extent must retain Part 1 CRS84/CRS84h")
			}
			crs, _ := common.CRSByURI(uri)
			if err := crs.ValidateBBox(bbox); err != nil {
				return fmt.Errorf("feature discovery extent: %w", err)
			}
		}
	}
	return nil
}
