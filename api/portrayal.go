package api

import (
	"context"
	stdmaps "maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/coverages"
	"github.com/mapseekai/ogc-api/internal/errutil"
	"github.com/mapseekai/ogc-api/maps"
	"github.com/mapseekai/ogc-api/response"
)

func (e *Engine) mapResponse(ctx context.Context, input Input, snapshot *Snapshot, collectionID string, values common.Query) (*response.Plan, string, error) {
	const operation = "maps.map"
	service := snapshot.portrayal
	layers := []maps.Layer{}
	query := make(common.Query, len(values))
	stdmaps.Copy(query, values)
	if collectionID != "" {
		service = snapshot.collections[collectionID].portrayal
		layers = append(layers, maps.Layer{ID: collectionID})
	} else if service != nil {
		if selection, ok := query["collections"]; ok {
			delete(query, "collections")
			if input.RawQuery != "" {
				selection = rawCollections(input.RawQuery)
			}
			if selection == "" || strings.Count(selection, ",") >= service.Limits.MaxLayers {
				return nil, operation, common.Invalid("collections")
			}
			seen := make(map[string]bool)
			for id := range strings.SplitSeq(selection, ",") {
				if input.RawQuery != "" {
					// ParseQuery already validated the escapes before dispatch.
					id, _ = url.QueryUnescape(id)
				}
				if prefix := snapshot.baseURL + "/collections/"; strings.HasPrefix(id, prefix) {
					var err error
					id, err = url.PathUnescape(strings.TrimPrefix(id, prefix))
					if err != nil {
						return nil, operation, common.Invalid("collections")
					}
				}
				if snapshot.collections[id].portrayal == nil || seen[id] {
					return nil, operation, common.Invalid("collections")
				}
				seen[id] = true
				layers = append(layers, maps.Layer{ID: id})
			}
		} else {
			ids := []string{}
			for id, collection := range snapshot.collections {
				if collection.portrayal != nil {
					ids = append(ids, id)
				}
			}
			slices.Sort(ids)
			for _, id := range ids {
				layers = append(layers, maps.Layer{ID: id})
			}
		}
	}
	if service == nil {
		return nil, operation, common.ErrNotFound
	}
	request, err := maps.ParseQuery(query, *service)
	if err != nil {
		return nil, operation, err
	}
	request.Format, err = e.negotiate(input.Accept, values["f"], service.Formats)
	if err != nil {
		return nil, operation, err
	}
	request.Conditions = response.Conditions{IfNoneMatch: input.IfNoneMatch, AcceptEncoding: input.AcceptEncoding}
	request.Layers = layers
	result, err := service.Renderer.RenderMap(ctx, request)
	if err != nil {
		return nil, operation, errutil.WithCleanup(err, result.Content.Close())
	}
	if result.Content.State == response.NotModified {
		if err := result.Content.ValidateResult(request.Format); err != nil {
			return nil, operation, errutil.WithCleanup(err, result.Content.Close())
		}
		// An explicit conditional result needs no rendered image geometry. The
		// engine still revalidates host state before handing this plan to the transport.
		plan, err := response.NewResult(result.Content, request.Conditions, false)
		if err != nil {
			return nil, operation, errutil.WithCleanup(err, result.Content.Close())
		}
		return plan, operation, nil
	}
	if err := maps.ValidateResult(request, result); err != nil {
		return nil, operation, errutil.WithCleanup(invalidProviderResult(err), result.Content.Close())
	}
	plan := response.New(200, result.Content)
	if result.CRS != common.CRS84 && result.CRS != "https://www.opengis.net/def/crs/OGC/1.3/CRS84" {
		plan.Headers["Content-Crs"] = "<" + result.CRS + ">"
	}
	coordinates := make([]string, len(result.BBox))
	for i, number := range result.BBox {
		coordinates[i] = strconv.FormatFloat(number, 'g', -1, 64)
	}
	plan.Headers["Content-Bbox"] = strings.Join(coordinates, ",")
	return plan, operation, nil
}

// rawCollections recovers the list boundary before decoding literal commas in IDs.
func rawCollections(raw string) string {
	for param := range strings.SplitSeq(raw, "&") {
		key, value, _ := strings.Cut(param, "=")
		name, _ := url.QueryUnescape(key)
		if name == "collections" {
			return value
		}
	}
	return ""
}

func (e *Engine) coverageResponse(ctx context.Context, input Input, collection collectionBinding, collectionID string, values common.Query) (*response.Plan, string, error) {
	const operation = "coverages.coverage"
	if collection.coverage == nil {
		return nil, operation, common.ErrNotFound
	}
	service := *collection.coverage
	request, err := coverages.ParseQuery(values, service)
	if err != nil {
		return nil, operation, err
	}
	request.CollectionID = collectionID
	request.Format, err = e.negotiate(input.Accept, values["f"], service.Formats)
	if err != nil {
		return nil, operation, err
	}
	content, err := service.Reader.ReadCoverage(ctx, request)
	if err != nil {
		return nil, operation, errutil.WithCleanup(err, content.Close())
	}
	plan, err := payloadPlan(content, request.Format)
	if err != nil {
		return nil, operation, err
	}
	plan.Headers["Content-Crs"] = "<" + request.CRS + ">"
	return plan, operation, nil
}
