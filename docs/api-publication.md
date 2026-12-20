# Publish collection and OpenAPI documents

English · [简体中文](api-publication.zh-CN.md) · [Documentation](README.md)

## Encode an authorized directory

Pass each authorized description to `api.EncodeCollection`, or pass a page and its `api.CollectionQuery` to `api.EncodeCollectionPage`. Both functions return JSON bytes as `[]byte`. Set `BaseURL` to the trusted public API prefix for the current group. Pass decoded IDs, including any literal slashes. Keep only public links on the input metadata.

```go
next := uint64(1)
body, err := api.EncodeCollectionPage(
	api.CollectionPage{NextOffset: &next},
	api.CollectionQuery{Limit: 100},
	api.CollectionDocumentOptions{
		BaseURL:           "https://maps.example.org/groups/east/ogc",
		PreserveEmptyText: true,
		OmitLinks:         []string{"parent"},
	},
)
```

The first page has `"collections":[]` and a `next` link with `offset=1`. Set `NumberMatched` to a pointer to include a visible count, including zero. `OmitNumberMatched` and `OmitNumberReturned` suppress the count fields independently.

The encoder builds `self` and `parent` links and includes `items` for metadata with `ItemType: "feature"`. It replaces input links with those three relations. Use `OmitLinks` to omit a relation throughout the response. `PreserveEmptyText` includes empty title and description values. To omit a field regardless of its value, set `OmitTitle` or `OmitDescription`. `PageFormat` adds an explicit JSON `f` to page links.

## Publish an OpenAPI document for dynamic IDs

Call `api.EncodeOpenAPI` with the operations the host exposes under its public `BaseURL`. Use OpenAPI schemas for path and query constraints. Built-in schema names include `LandingPage`, `Collection`, `Collections`, `FeatureCollection`, `Feature`, and `Problem`. Declare additional schemas in `Schemas` and refer to them with local JSON Pointers. Each path placeholder needs a matching path parameter.

```go
definition, err := api.EncodeOpenAPI(api.OpenAPIDeclaration{
	BaseURL: "https://maps.example.org/groups/east/ogc",
	Title:   "Authorized features",
	Operations: []api.OpenAPIOperation{{
		Path:   "/collections/{collectionId}/items",
		Method: "GET",
		ID:     "items",
		Parameters: []api.OpenAPIParameter{
			{Name: "collectionId", In: "path", Schema: api.OpenAPISchema{"type": "string", "format": "uuid"}},
			{Name: "limit", In: "query", Schema: api.OpenAPISchema{"type": "integer", "minimum": 1, "maximum": 200}},
		},
		Responses: map[string]api.OpenAPIResponse{
			"200": {
				Description: "Successful response",
				Content: map[string]api.OpenAPISchema{
					common.GeoJSON: {"$ref": "#/components/schemas/FeatureCollection"},
				},
			},
		},
	}},
})
```

Add filtering or pagination parameters to `Parameters` and host status codes to `Responses`. Publish legacy operations with `Deprecated`. Set `ConditionalRead` on a GET or HEAD with a 200 response to document `If-None-Match`, `ETag`, and 304. Set `MaxDocumentBytes` to bound the JSON output. Continue to bind and authorize runtime requests through the host.

Declare HTTP authentication or API key schemes in `SecuritySchemes`. Use `[]api.OpenAPISecurityRequirement{{"apiKey"}, {"basicAuth"}}` to document either scheme. Put multiple scheme names in one requirement when the host requires them together. An operation with a non-nil empty `Security` slice clears inherited requirements. [OpenAPI 3.0.3 security requirements](https://spec.openapis.org/oas/v3.0.3#security-requirement-object)

## Pass decoded query values to the engine

When the transport already decoded the query, set `Input.DecodedQuery` to a pointer to its `url.Values` and leave `RawQuery` empty. Bound raw bytes before decoding. Preserve every occurrence and keep the map and its slices stable during `Handle`. The engine counts occurrences and the decoded bytes of every name and value. Names are case-sensitive. Each name must have one value, including an explicit empty string when present. The engine uses the same operation rules for format negotiation, pagination, and filtering.
