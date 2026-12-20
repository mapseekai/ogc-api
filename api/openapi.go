package api

import (
	"slices"

	"github.com/mapseekai/ogc-api/common"
)

type openPaths map[string]map[string]any

func (s *Snapshot) openAPI(title, description string) map[string]any {
	paths := openPaths{
		"/":            map[string]any{"get": openOperation("landingPage", "API discovery", []string{common.JSON}, nil, "LandingPage")},
		"/conformance": map[string]any{"get": openOperation("conformance", "Declared conformance classes", []string{common.JSON}, nil, "Conformance")},
		"/api":         map[string]any{"get": openOperation("apiDefinition", "OpenAPI definition", []string{"application/vnd.oai.openapi+json;version=3.0", common.JSON}, nil, "")},
		"/collections": map[string]any{"get": openOperation("collections", "Available collections", []string{common.JSON}, nil, "Collections")},
	}
	ids, featureIDs, tileIDs := []string{}, []string{}, []string{}
	tileFormats := []string{}
	tileType, mixedTiles := "", false
	allowsEmptyTiles := false
	var maxLimit, defaultLimit uint64
	commonDefault := true
	allowsOffset := false
	for id, c := range s.collections {
		ids = append(ids, id)
		if c.features != nil {
			allowsOffset = allowsOffset || c.features.Options.OffsetPagination
			if len(featureIDs) == 0 {
				defaultLimit = c.features.Options.DefaultLimit
			} else if defaultLimit != c.features.Options.DefaultLimit {
				commonDefault = false
			}
			maxLimit = max(maxLimit, c.features.Options.MaxLimit)
			featureIDs = append(featureIDs, id)
		}
		if len(c.tiles) > 0 {
			tileIDs = append(tileIDs, id)
			for _, set := range c.tiles {
				if tileType != "" && tileType != set.service.DataType {
					mixedTiles = true
				}
				tileType = set.service.DataType
				tileFormats = append(tileFormats, set.service.Formats...)
				allowsEmptyTiles = allowsEmptyTiles || set.service.AllowNoContent
			}
		}
	}
	if s.collectionPaging != nil {
		limitSchema := map[string]any{"type": "integer", "minimum": 1, "default": s.collectionPaging.DefaultLimit}
		description := "Directory page size; values above maximum are rejected"
		if s.collectionPaging.ClampLimit {
			description = "Directory page size capped at the server limit"
			limitSchema["x-ogc-max-limit"] = s.collectionPaging.MaxLimit
		} else {
			limitSchema["maximum"] = s.collectionPaging.MaxLimit
		}
		parameters := []any{
			queryParameter("limit", description, limitSchema),
			queryParameter("offset", "Public non-negative directory position (opt-in extension)", map[string]any{"type": "integer", "minimum": 0, "default": 0}),
		}
		paths["/collections"] = map[string]any{"get": openOperation("collections", "Available authorized collections, paged", []string{common.JSON}, parameters, "Collections")}
	}
	slices.Sort(ids)
	slices.Sort(featureIDs)
	slices.Sort(tileIDs)
	slices.Sort(tileFormats)
	tileFormats = slices.Compact(tileFormats)
	if len(ids) > 0 {
		paths["/collections/{collectionId}"] = map[string]any{"get": openOperation("collection", "Collection metadata", []string{common.JSON}, []any{pathParameter("collectionId", ids)}, "Collection")}
	}
	if len(featureIDs) > 0 {
		limit := map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit}
		if commonDefault {
			limit["default"] = defaultLimit
		}
		parameters := []any{pathParameter("collectionId", featureIDs), queryParameter("limit", "Maximum returned features; values above the collection limit are clamped", limit),
			queryParameter("bbox", "Four/six native-axis coordinates in bbox-crs; omission defaults to CRS84/CRS84h, independently of output crs", map[string]any{"type": "array", "minItems": 4, "maxItems": 6, "items": map[string]any{"type": "number"}, "oneOf": []any{map[string]any{"minItems": 4, "maxItems": 4}, map[string]any{"minItems": 6, "maxItems": 6}}}),
			queryParameter("datetime", "RFC3339 instant or interval; .. represents an open bound", map[string]any{"type": "string"}),
			queryParameter("cursor", "Provider-defined opaque pagination cursor (extension)", map[string]any{"type": "string"})}
		if allowsOffset {
			parameters = append(parameters, queryParameter("offset", "Skip this many authorized matching features only on collections enabling offset; mutually exclusive with cursor (extension, not keyset pagination)", map[string]any{"type": "integer", "minimum": 0}))
		}
		names := []string{}
		for _, c := range s.collections {
			if c.features != nil {
				names = append(names, c.features.Options.FilterProperties...)
			}
		}
		slices.Sort(names)
		names = slices.Compact(names)
		for _, name := range names {
			parameters = append(parameters, queryParameter(name, "Equality predicate on collections that declare this property", map[string]any{"type": "string"}))
		}
		parameters = s.featureFilterParameters(parameters, paths)
		itemParameters := []any{pathParameter("collectionId", featureIDs), pathParameter("featureId", nil)}
		crsValues := s.featureCRSValues()
		if len(crsValues) > 0 {
			parameter := queryParameter("crs", "Output geometry CRS in native axes; explicit non-default GeoJSON establishes prior arrangement. Validated against each collection's crs list; default is CRS84/CRS84h, not storageCrs", map[string]any{"type": "string", "format": "uri", "enum": crsValues})
			parameters = append(parameters, parameter, queryParameter("bbox-crs", "CRS of bbox in native axes/dimensions, requires bbox; independent of output crs and filter-crs. Explicit value must be supported by the collection", map[string]any{"type": "string", "format": "uri", "enum": crsValues}))
			itemParameters = append(itemParameters, parameter)
		}
		items := openOperation("items", "Query features", []string{common.GeoJSON}, parameters, "FeatureCollection")
		item := openOperation("item", "Read one feature", []string{common.GeoJSON}, itemParameters, "Feature")
		if len(crsValues) > 0 {
			featureCRSResponses(items)
			featureCRSResponses(item)
		}
		paths["/collections/{collectionId}/items"] = map[string]any{"get": items}
		paths["/collections/{collectionId}/items/{featureId}"] = map[string]any{"get": item}
	}
	if len(s.grids) > 0 {
		matrixIDs := []string{}
		for id := range s.grids {
			matrixIDs = append(matrixIDs, id)
		}
		slices.Sort(matrixIDs)
		paths["/tileMatrixSets"] = map[string]any{"get": openOperation("tileMatrixSets", "Available tile grids", []string{common.JSON}, nil, "")}
		paths["/tileMatrixSets/{tileMatrixSetId}"] = map[string]any{"get": openOperation("tileMatrixSet", "Tile matrix set definition", []string{common.JSON}, []any{pathParameter("tileMatrixSetId", matrixIDs)}, "")}
	}
	if len(tileIDs) > 0 {
		prefix := "ogc.collection"
		if !mixedTiles {
			prefix += "." + tileType
		}
		collection := pathParameter("collectionId", tileIDs)
		paths["/collections/{collectionId}/tiles"] = map[string]any{"get": openOperation(prefix+".getTileSetsList", "Collection tilesets", []string{common.JSON}, []any{collection}, "")}
		paths["/collections/{collectionId}/tiles/{tileMatrixSetId}"] = map[string]any{"get": openOperation(prefix+".getTileSet", "Tileset metadata", []string{common.JSON}, []any{collection, pathParameter("tileMatrixSetId", nil)}, "")}
		params := []any{collection, pathParameter("tileMatrixSetId", nil), pathParameter("tileMatrix", nil), pathParameter("tileRow", nil), pathParameter("tileCol", nil)}
		operation := openOperation(prefix+".getTile", "Read a tile", tileFormats, params, "binary")
		if allowsEmptyTiles {
			responses := operation["responses"].(map[string]any)
			responses["204"] = map[string]any{"description": "Legitimate empty tile, only for collection/matrix-set services explicitly configured to allow no content; no response body"}
		}
		paths["/collections/{collectionId}/tiles/{tileMatrixSetId}/{tileMatrix}/{tileRow}/{tileCol}"] = map[string]any{"get": operation}
	}
	s.addCapabilityPaths(paths)
	// Handle evaluates conditions uniformly after dispatch, including wildcard
	// requests for representations without an explicit entity tag.
	for _, methods := range paths {
		if get, ok := methods["get"]; ok {
			addConditionalRead(get.(map[string]any))
		}
	}
	return openDocument(title, description, "1.0.0", s.baseURL, paths, map[string]any{"schemas": openSchemas()})
}

func openDocument(title, description, version, baseURL string, paths openPaths, components map[string]any) map[string]any {
	return map[string]any{
		"openapi":    "3.0.3",
		"info":       map[string]any{"title": title, "description": description, "version": version},
		"servers":    []any{map[string]string{"url": baseURL}},
		"paths":      paths,
		"components": components,
	}
}

func openOperation(id, description string, media []string, parameters []any, schema string) map[string]any {
	parameters = append(slices.Clone(parameters), queryParameter("f", "Explicit output media type or documented short format name", map[string]any{"type": "string"}))
	content := map[string]any{}
	for _, format := range media {
		definition := map[string]any{"type": "object"}
		if schema == "raw" {
			definition = map[string]any{}
		} else if schema == "binary" {
			definition = map[string]any{"type": "string", "format": "binary"}
		} else if schema != "" {
			definition = map[string]any{"$ref": "#/components/schemas/" + schema}
		}
		content[format] = map[string]any{"schema": definition}
	}
	problem := map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Problem"}}
	return openOperationFields(id, description, parameters, map[string]any{
		"200": map[string]any{"description": "Successful response", "content": content},
		"default": map[string]any{
			"description": "Protocol or backend error",
			"content":     map[string]any{common.ProblemJSON: problem, common.JSON: problem},
		},
	})
}

func openOperationFields(id, summary string, parameters []any, responses map[string]any) map[string]any {
	operation := map[string]any{"parameters": parameters, "responses": responses}
	if id != "" {
		operation["operationId"] = id
	}
	if summary != "" {
		operation["summary"] = summary
	}
	return operation
}

func addConditionalRead(operation map[string]any) {
	text := map[string]any{"type": "string"}
	operation["parameters"] = append(operation["parameters"].([]any), map[string]any{
		"name": "If-None-Match", "in": "header", "schema": text,
		"description": "Entity tags for weak comparison, or * to match any current representation",
	})
	tag := map[string]any{"description": "Entity tag of the selected representation, when available", "schema": text}
	responses := operation["responses"].(map[string]any)
	success := responses["200"].(map[string]any)
	headers, _ := success["headers"].(map[string]any)
	if headers == nil {
		headers = make(map[string]any)
		success["headers"] = headers
	}
	headers["ETag"] = tag
	responses["304"] = map[string]any{
		"description": "Conditional request matched the selected representation. No response body.",
		"headers":     map[string]any{"ETag": tag},
	}
}

func openSchemas() map[string]any {
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	array := func(name string) map[string]any { return map[string]any{"type": "array", "items": ref(name)} }
	text := map[string]any{"type": "string"}
	return map[string]any{
		"Link":              map[string]any{"type": "object", "required": []string{"href", "rel"}, "properties": map[string]any{"href": text, "rel": text, "type": text, "title": text, "templated": map[string]any{"type": "boolean"}}},
		"LandingPage":       map[string]any{"type": "object", "required": []string{"links"}, "properties": map[string]any{"title": text, "description": text, "links": array("Link")}},
		"Conformance":       map[string]any{"type": "object", "required": []string{"conformsTo"}, "properties": map[string]any{"conformsTo": map[string]any{"type": "array", "items": text}}},
		"Collection":        map[string]any{"type": "object", "required": []string{"id", "links"}, "properties": map[string]any{"id": text, "title": text, "description": text, "links": array("Link"), "extent": map[string]any{"type": "object"}, "itemType": text, "crs": map[string]any{"type": "array", "items": map[string]any{"type": "string", "format": "uri"}}, "storageCrs": map[string]any{"type": "string", "format": "uri"}, "storageCrsCoordinateEpoch": map[string]any{"type": "number"}}},
		"Collections":       map[string]any{"type": "object", "required": []string{"collections", "links"}, "properties": map[string]any{"collections": array("Collection"), "links": array("Link"), "numberReturned": map[string]any{"type": "integer", "minimum": 0}, "numberMatched": map[string]any{"type": "integer", "minimum": 0}}},
		"Feature":           map[string]any{"type": "object", "required": []string{"type", "geometry", "properties"}, "properties": map[string]any{"type": map[string]any{"type": "string", "enum": []string{"Feature"}}, "id": map[string]any{"oneOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "number"}}}, "geometry": map[string]any{"type": "object", "nullable": true}, "properties": map[string]any{"type": "object", "nullable": true}, "links": array("Link")}},
		"FeatureCollection": map[string]any{"type": "object", "required": []string{"type", "features", "links", "numberReturned"}, "properties": map[string]any{"type": map[string]any{"type": "string", "enum": []string{"FeatureCollection"}}, "features": array("Feature"), "links": array("Link"), "numberReturned": map[string]any{"type": "integer", "minimum": 0}, "numberMatched": map[string]any{"type": "integer", "minimum": 0}, "timeStamp": map[string]any{"type": "string", "format": "date-time"}}},
		"Queryables":        map[string]any{"type": "object", "required": []string{"$schema", "$id", "type", "properties", "additionalProperties"}, "properties": map[string]any{"$schema": text, "$id": text, "type": map[string]any{"type": "string", "enum": []string{"object"}}, "properties": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "object"}}, "additionalProperties": map[string]any{"type": "boolean"}}},
		"Problem":           map[string]any{"type": "object", "required": []string{"type", "title", "status", "code", "description"}, "properties": map[string]any{"type": text, "title": text, "status": map[string]any{"type": "integer"}, "detail": text, "code": text, "description": text}},
	}
}

func pathParameter(name string, enum []string) map[string]any {
	schema := map[string]any{"type": "string"}
	if len(enum) > 0 {
		schema["enum"] = enum
	}
	return map[string]any{"name": name, "in": "path", "required": true, "schema": schema}
}

func queryParameter(name, description string, schema map[string]any) map[string]any {
	return map[string]any{"name": name, "in": "query", "required": false, "description": description, "style": "form", "explode": false, "schema": schema}
}

func (s *Snapshot) featureFilterParameters(parameters []any, paths openPaths) []any {
	ids := []string{}
	languages := []string{}
	crsValues := []string{common.CRS84, common.CRS84h}
	for id, collection := range s.collections {
		if collection.features == nil || collection.features.Options.Filter == nil {
			continue
		}
		ids = append(ids, id)
		for _, language := range collection.features.Options.Filter.Languages {
			languages = append(languages, string(language))
		}
		for _, crs := range collection.features.Options.Filter.AdditionalCRS {
			crsValues = append(crsValues, crs.URI)
		}
	}
	if len(ids) == 0 {
		return parameters
	}
	slices.Sort(ids)
	slices.Sort(languages)
	languages = slices.Compact(languages)
	slices.Sort(crsValues)
	crsValues = slices.Compact(crsValues)
	paths["/collections/{collectionId}/queryables"] = map[string]any{"get": openOperation("queryables", "Declared queryable names, types and filter capabilities", []string{"application/schema+json", common.JSON}, []any{pathParameter("collectionId", ids)}, "Queryables")}
	parameters = append(parameters,
		queryParameter("filter", "CQL2 predicate, ANDed with bbox, datetime and property predicates; only collections with queryables enable this profile", map[string]any{"type": "string"}),
		queryParameter("filter-lang", "Encoding of filter; requires filter. Collection-specific languages are listed in queryables", map[string]any{"type": "string", "enum": languages, "default": "cql2-text"}),
		queryParameter("filter-crs", "Literal CRS in native axes, independently of bbox-crs and output crs; requires filter and matching dimensions. Omission uses CRS84/CRS84h per literal. Additional CRS needs explicit collection filter capability", map[string]any{"type": "string", "format": "uri-reference", "enum": crsValues}),
	)
	return parameters
}

func (s *Snapshot) featureCRSValues() []string {
	values := []string{}
	for _, collection := range s.collections {
		if collection.features == nil || collection.features.Options.CRS == nil {
			continue
		}
		for _, crs := range collection.features.Options.CRS.Supported {
			values = append(values, crs.URI)
		}
	}
	slices.Sort(values)
	return slices.Compact(values)
}

func featureCRSResponses(operation map[string]any) {
	responses := operation["responses"].(map[string]any)
	responses["200"].(map[string]any)["headers"] = map[string]any{
		"Content-Crs": map[string]any{"description": "Part 2 collections: actual geometry CRS URI in angle brackets, including default responses; axes follow the referenced CRS", "schema": map[string]any{"type": "string"}},
	}
	responses["400"] = map[string]any{"description": "Invalid, unsupported or dimension-incompatible collection CRS parameter", "content": responses["default"].(map[string]any)["content"]}
}
