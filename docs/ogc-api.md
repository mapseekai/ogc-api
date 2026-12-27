# Publish an OGC API

English · [简体中文](ogc-api.zh-CN.md) · [Documentation](README.md)

Use `api.Engine` to serve OGC API Features, Tiles, Maps, Coverages, and Processes from your own data backends. You need a trusted public `BaseURL` (including any deployment prefix) and an implementation of the provider interface for each resource you publish.

`api.Engine` runs alongside `server.Engine` and shares `response.Payload`, `response.Plan`, and the same explicit close contract.

## Publish a collection

Pass your `features.Reader` to this constructor. It exposes a `roads` collection, enables filtering on `name`, and sets the default page size to 100.

```go
package application

import (
	"time"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func NewFeatureAPI(publicURL string, reader features.Reader) (*api.Engine, error) {
	snapshot, err := api.NewSnapshot(api.Catalog{
		Title:   "Spatial data service",
		BaseURL: publicURL,
		Collections: []api.Collection{{
			Metadata: common.Collection{ID: "roads", Title: "Roads"},
			Features: &features.Service{
				Reader: reader,
				Options: features.Options{
					DefaultLimit:     100,
					MaxLimit:         1000,
					FilterProperties: []string{"name"},
				},
			},
		}},
	})
	if err != nil {
		return nil, err
	}
	return api.New(api.Config{
		Catalog:       api.Static(snapshot),
		MaxConcurrent: 2048,
		Timeout:       10 * time.Second,
	})
}
```

Set `BaseURL` to a trusted absolute URL without a query string, user credentials, or fragment. For a landing page at `/ogc/`, use `https://example.org/ogc`. Next, [connect an HTTP server](adapter-guide.md) to pass raw `EscapedPath`, `RawQuery`, headers, and request body to `Handle`. Request `/ogc/collections/roads/items?name=Main&limit=1` to test the endpoint.

Apply authorization, `bbox`, `datetime`, and declared property filters before paging. Handle antimeridian crossings in CRS84 and standard filtering for empty geometry or missing time fields in your `features.Reader`. The engine enforces these query rules:

- `limit` defaults to 10 and caps at 1000 unless you configure a collection limit. Positive integers above the maximum (including decimals outside `uint64`) clamp to the maximum. Zero, negative numbers, and non-integers return 400. This follows Features 1.0.1 `/req/core/fc-limit-response-1`.
- `cursor` is an explicit extension interpreted by your reader. Return `Page.NextCursor` to emit a `next` link. Unknown query parameters return 400 so filters are not silently ignored.
- Set `features.Options.OffsetPagination` to enable `offset`, which cannot be combined with `cursor`. Apply `Query.Offset` after authorization and all filters, and return `Page.NextOffset` when another page exists. Enable `Catalog.CollectionPaging` separately for lazy `/collections` paging. See [Page through features and catalogs](pagination.md).
- Set `features.Options.CRS` to enable Part 2 `bbox-crs` and `crs` handling. Return the actual output CRS in `Page.CRS` or `Feature.CRS` so responses carry `Content-Crs`. See [Configure coordinate systems for Features](features-crs.md).
- Configure `features.Options.Filter` to enable Part 3 `filter`, `filter-lang`, `filter-crs`, and `/queryables`. The engine parses CQL2 Text and JSON into a typed AST in `Query.Filter.Expression` and combines it with existing predicates using AND. See [Filter features with CQL2](features-filtering.md).

For repeated list requests, call `parse, err := options.PrepareQuery()` once and check the error before using `parse(values)`. The function snapshots the policy and supports concurrent use. The API engine prepares it when binding a collection. Use `features.ParseQuery` to validate the supplied options on each call.

Return one owned feature per `Next(ctx)` call and `io.EOF` when done. Use a string, `json.Number`, or built-in integer or floating-point value for `features.Feature.ID`. The engine encodes one feature at a time without buffering the full page, then closes the iterator. See [a working Reader](../api/config_test.go).

## Filter by time

Features, Maps, and Coverages accept an RFC 3339 instant or an inclusive interval in `datetime`. Use `../2026-10-14T00:00:00Z` for an open start. Encode a positive timezone offset as `%2B01:00` in a URL.

Use two digits for the hour, a decimal point for fractional seconds, and uppercase `T` and `Z` by default. The engine preserves nanosecond precision, so `.1234567890Z` and `.123456789Z` denote the same fraction. A nonzero digit after the ninth fractional place, even on one interval endpoint, returns 400 before the reader or renderer runs. Invalid offsets such as `+24:00` also return 400.

## Find a route

Paths are relative to `BaseURL`. Only bound capabilities register routes. Inspect `/api` for the OpenAPI 3.0.3 description of the current snapshot.

| Resource | Methods | Provider or configuration |
| --- | --- | --- |
| `/`, `/api`, `/conformance` | GET and HEAD | Valid catalog |
| `/collections`, `/collections/{id}` | GET and HEAD | Published collection |
| `/collections/{id}/items`, `/collections/{id}/items/{featureId}` | GET and HEAD | `features.Reader` (`Items` and `Item`) |
| `/collections/{id}/queryables` | GET and HEAD | `features.Options.Filter` |
| `/tileMatrixSets`, `/tileMatrixSets/{id}` | GET and HEAD | Published tile matrix sets |
| `/collections/{id}/tiles`, `/collections/{id}/tiles/{tms}` | GET and HEAD | `tiles.Service` |
| `/collections/{id}/tiles/{tms}/{matrix}/{row}/{col}` | GET and HEAD | `tiles.Reader` |
| `/collections/{id}/map` | GET and HEAD | `maps.Renderer` |
| `/map` | GET and HEAD | `Catalog.Map` and published collection maps |
| `/collections/{id}/coverage`, `/collections/{id}/schema` | GET and HEAD | `coverages.Reader` and optional schema |
| `/collections/{id}/coverage/domainset`, `/collections/{id}/coverage/rangetype` | GET and HEAD | Paired `Service.DomainSet` and `RangeType` |
| `/processes`, `/processes/{id}` | GET and HEAD | Published process |
| `/processes/{id}/execution` | POST | `Validator` and either `Executor` or `Submitter` |
| `/jobs` | GET and HEAD | `JobLister` |
| `/jobs/{id}`, `/jobs/{id}/results` | GET and HEAD | `JobReader` |
| `/jobs/{id}` | DELETE | `Dismisser` |

`common.ValidID` validates published and requested identifiers. It accepts Unicode, non-numeric matrix IDs, and escaped slashes. It rejects empty IDs, dot segments, control characters, and malformed UTF-8.

## Share a tile reader or renderer

Start the [sample service](../README.md#run-the-sample-service). These two requests read the same 512 by 128 tile through OGC API Tiles and WMTS.

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/tiles/local/10m/1/1' \
  -o tile.png
```

```bash
curl --fail \
  'http://127.0.0.1:8080/tiles/world/default/local/10m/1/1.png' \
  -o wmts-tile.png
```

Bind the same `tiles.Reader` and `maps.Renderer` instances to `server.Handlers` so both protocol families share one backend.

```go
handlers.GetTile = tiles.WMTS(tileReader)
handlers.GetMap = maps.WMS(mapRenderer, limits)
```

`tiles.Reader.ReadTile` accepts a string matrix ID, `uint64` row and column, format, and resource ID, and returns `response.Bytes` or `response.Stream`. When you convert WMTS metadata with `tiles.FromWMTS`, pass `metersPerUnit` explicitly for the CRS. Matrix IDs are never converted to implicit numeric zoom levels.

The WMS bridge preserves layer order, styles, dimensions, and normalized XY axis bounds. To publish `/map`, set `Catalog.Map` and attach collection maps. Its default `bbox` populates the landing page CRS84 extent, and its CRS list comes from the service. Map bounds are two-dimensional. The service rejects known three-dimensional CRSs at publication and respects the native axes of known geographic CRSs.

For `/map`, pass `collections` as an ordered list of local IDs or full collection URLs from this snapshot, which flow into `Request.Layers`. In a raw query, separate layers with literal commas. Encode a comma inside one ID as `%2C`. Clients that escape the whole list must escape each entry separately. In `DecodedQuery`, commas already separate entries. Use a full local collection URL with an escaped path segment to represent such an ID. Omit `collections` to draw all collection maps in ID order. Empty, duplicate, unknown, or excessive selections (over `MaxLayers`) return 400, and external URLs are never fetched. Collection maps reject `collections`.

Both collection and dataset map links use a negotiable URL where callers choose a format via `Accept`, and the `f` parameter continues to work. If a client supplies only `width` or `height`, calculate the other dimension before allocating pixels, enforce the size budget, and return the actual dimensions, bounds, and CRS. `Content-Bbox` describes the rendered area. Default CRS84 responses can omit `Content-Crs`.

## Read a coverage

The sample service returns a temperature field in CoverageJSON.

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/coverage?subset=x(0:1),y(0:1)&properties=temperature'
```

Without `bbox-crs`, the coverage endpoint accepts four or six coordinates in geographic order. For an explicitly selected known CRS, supply its exact dimension and native axis order.

The read profile follows draft 19-087, version `1.0.0rc4`. Declare axes and fields in the service before serving requests. The engine parses `bbox`, `bbox-crs`, `datetime`, `subset`, `subset-crs`, `properties`, `crs`, and `f`, while your backend decodes and resamples the data. Combine a range and a slice with `subset=x(1:10),time("2026-10-14T00:00:00Z")`.

`Schema` carries external range field metadata. Supply `DomainSet` and `RangeType` together as nonempty CIS JSON objects. The snapshot copies and encodes them within the metadata budget and publishes followable links. Your provider must keep axes, units, and range semantics consistent with coverage responses.

## Page through processes

Request `/processes?limit=1&f=json` and follow each `next` link until it disappears. Both `self` and `next` preserve the explicit format parameter. The default page size is 10 and the maximum is 1000. Keep the same authorization scope across requests. See the [page replay example](release-v0.1.0-rc.2.md#replay-a-page).

## Execute a process

Register a `Validator` for each process. The engine checks document structure, duplicate keys, parameter names, required inputs, output selection, and transmission modes. Your validator checks schema instances, cardinality, and formats. Unknown `mode` values and callback options are rejected.

Use `Executor` for synchronous execution and `Submitter` with a `JobReader` for asynchronous execution. You can implement either or both. A client requests a job with `Prefer: respond-async`. A synchronous-only process ignores that preference. Successful submission returns 201, a `Location` header, and job status. Give jobs a lifetime independent of the submission context. Your job system owns persistence, recovery, and concurrency limits.

Omit `outputs` to request all declared outputs. To run a process without returning any outputs, send `"outputs":{}`. Document mode then returns `{}`. `processes.Execute.Outputs` uses `json:"outputs,omitzero"`, so Go 1.24 and later preserve the difference between a `nil` map and a non-nil empty map when marshaling JSON. Keep that distinction in storage and custom encoders. See the [v0.2.1 release notes](release-v0.2.1.md).

If you omit `OutputTransmission` or leave it empty, `Service.Normalize` defaults to `value` both before and after `Prepare`. Declare `reference` explicitly to allow link responses.

When both execution modes are available, `Prefer: wait=1, respond-async` and `Prefer: respond-async=""` both select a job. Preference names must use ASCII characters. A quoted extension such as `Prefer: example="alpha, respond-async, beta"` leaves the request synchronous. An async-only process always submits a job. The engine sends `Preference-Applied: respond-async` only when it honors that preference.

| Selection | Result |
| --- | --- |
| One raw value (default) | JSON value or stream |
| Multiple raw values | Sequential `multipart/related` parts closed after reading |
| All references | 204 with `Link` headers |
| Document | JSON object within the 8 MiB default limit |
| Unfinished job results | 404 with `result-not-ready` |

Use streams or references for large binary results and binary responses with extra `Content-Encoding`. The library never fetches input or reference URLs and creates no scheduler or job database. Check job visibility for the caller on every request. The engine also verifies that returned `ProcessID` values are visible in the current snapshot.

### Read results and dismiss a job

If a client requests an unknown output at execution time, the engine returns 400. If a saved output no longer exists in the process description when the client reads `/jobs/{id}/results`, the engine returns 500. Inspect `Plan.ProtocolError` on the server and compare the saved selection against the current process description.

Send `Accept: application/json` with `DELETE /jobs/{id}`. Unknown or hidden jobs return 404. For a visible job, an incompatible `Accept` returns 406 before dismissal. For example, `Accept: application/json;q=0, application/json;profile=""` requires an explicit empty `profile` and excludes plain JSON. The engine checks the request context immediately before calling `Dismiss`. Dismissal results must preserve the validated job ID and process ID. If the connection drops after dispatch, check the job status before retrying.

## Replace a catalog

Create the engine once with `api.Config{Catalog: publication.Load}`. Call the following function to publish a new snapshot without interrupting active requests. If validation fails, the previous snapshot remains active.

```go
package application

import "github.com/mapseekai/ogc-api/api"

func Replace(publication *api.AtomicCatalog, catalog api.Catalog) error {
	next, err := api.NewSnapshot(catalog)
	if err != nil {
		return err
	}
	return publication.Publish(next)
}
```

Do not close old connection pools, clients, or backend resources immediately after `Publish`. Keep them alive until [in-flight responses finish](high-concurrency.md).

`AtomicCatalog` covers one visibility scope and does not provide authorization. For multi-tenant deployments, implement `CatalogProvider(ctx, scope)` and select a filtered snapshot from trusted routing and identity, never from query parameters. Discovery documents default to `Cache-Control: private, no-cache`.

## Handle response ownership and strict boundaries

Every returned payload, iterator, or results object transfers ownership to the engine, even when returned alongside an error. Call `Plan.Finish` once on every exit path, including success, HEAD, 304, cancellation, and send errors. Repeated calls return the same outcome without closing resources twice.

Use `common.ErrNotFound`, `common.ErrForbidden`, and `common.ErrUnavailable` so errors map to safe protocol responses across REST and WMS or WMTS bridges. Private error causes go only to diagnostics. `OnFinish` runs as a host callback. Panics from callbacks or `Close` propagate to the host after remaining outputs are closed and concurrency slots are released.

Keep these strict boundaries in mind:

- `processes.Service.Prepare(maxDescriptionBytes int)` requires a positive byte budget. `api.NewSnapshot` calls it with the remaining catalog budget.
- Explicit `response` and `transmissionMode` values in execution documents must use allowed string enums. `format.mediaType` and `format.encoding` cannot be `null`, and `format.schema` must be a string or object. Input `null` checks belong to your process validator.
- Processes OpenAPI describes JSON raw outputs as scalar, array, object, or `null`, binary and multipart outputs with binary schemas, and reference outputs as 204 with `Link` headers.
- Raw streams and multipart responses stay lazy. Metadata and document encoding stay within their byte budgets.
- Add `Catalog.ConformsTo` entries only for conformance classes you verified on the deployment. OpenAPI generation does not automatically declare the full OAS class because HTML `service-doc` is not generated. See [Protocol support](compatibility.md) and the [October 15, 2026 CITE results](cite-results-2026-10-15.md).

## Enable optional resource policies

- Set `api.Config.RequireAccept` or call `common.NegotiateIntersection` to require both `f` and `Accept`. An unknown format returns 400 and an excluded representation returns 406. By default, `f` takes precedence. `Config.CustomizeProblem` receives a copy of the public problem fields and returns a 4xx or 5xx status and public fields for `application/problem+json`.
- Set `cql2.Options.QuotedPropertyNames` or `features.FilterOptions.QuotedPropertyNames` to match quoted names such as `"road name"` and `"a""b"` against declared queryables. Escaped quotes decode once.
- Use `common.DatetimeOptions.Parse` or set `features.Options.Datetime` to also accept lowercase `t` and `z`. `AllowLeapSecond` accepts second `60` only at `23:59` UTC on June 30 or December 31. It checks the calendar window without consulting a historical leap table.
- Call `features.EncodeCollection` before sending headers to validate a full page. Supply positive limits for feature count, bytes per feature, and total bytes. The encoder closes the page on both success and failure. Keep `features.Stream` for incremental delivery.

## Next steps

- [Connect an HTTP server](adapter-guide.md) to mount `api.Engine` in `net/http`, Gin, or Fiber.
- [Handle conditional reads](conditional-responses.md) to support `If-None-Match`, 204, and 304 responses.
- [Size a deployment for concurrent requests](high-concurrency.md) to configure admission limits, timeouts, and snapshot draining.
- [Protocol support](compatibility.md) lists wire rules, axis ordering, and default limits.
