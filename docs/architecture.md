# How a request reaches a provider

English · [简体中文](architecture.zh-CN.md) · [Documentation](README.md)

`ogc-api` separates protocol rules from storage, rendering, and HTTP servers. The host authenticates the caller, selects a trusted scope, and manages the connection. The engine loads one immutable snapshot for that scope, validates the request, and calls a provider. The host owns the response plan until it calls `Finish`.

## Request flow

Both engines follow the same snapshot and response lifecycle, but they do not force REST JSON, WMS key-value pairs, and WMTS REST paths into one request parser. Keeping them separate avoids ambiguous parameter rules while letting both reuse `response` ownership and internal concurrency admission.

```text
Host HTTP route and auth middleware
  |
  +---> api.Engine (resource-oriented OGC APIs)
  |       |-- Strip prefix, split path, decode each segment once
  |       |-- Load one snapshot from AtomicCatalog or CatalogProvider
  |       |-- Match dynamic routes before pre-encoded documents
  |       |-- Parse common, cql2, features, tiles, maps, coverages, or processes input
  |       +-- Call the bound Reader, Renderer, or process service
  |
  +---> server.Engine (WMS and WMTS)
          |-- Read raw query or escaped path into server.Input
          |-- Load one snapshot from CatalogProvider or server.Static
          |-- Parse with kvp, wms, or wmts against the snapshot
          +-- Call server.Handlers
  |
  v
response.Payload (bytes, stream, headers, validators)
  |
  v
response.Plan (status, headers, body, finish callback)
  |
  v
Host writes response -> Plan.Finish -> close body, cancel context, release slot
```

## Two entry points

| Entry point | What the engine resolves | Provider boundary |
| --- | --- | --- |
| [api.Engine](../api/engine.go) | Resource path, query, representation, and collection capabilities | Reader, renderer, or process service bound to the snapshot |
| [server.Engine](../server/) | WMS or WMTS version, operation, layer, style, and matrix | `server.Handlers` bound to the engine |

For resource requests, `api.Engine` strips the deployment prefix, splits the path on slashes, and decodes each segment once. An escaped slash stays inside the identifier. Dynamic directories take precedence over cached documents. The dispatcher matches the complete path before checking the HTTP method. For example, `/collections/roads/map/extra` returns 404 without calling either renderer, and `POST` to a valid map returns 405.

For WMS and WMTS, `kvp` preserves encoded separators and empty positions. Protocol packages interpret version-specific parameters, axes, grid limits, and dimensions. They encode capabilities and exceptions with bounded XML helpers. Direct callers can also use `wms.Parse`, `wmts.Parse`, or `wmts.Router.Match` without `server.Engine`. See [protocol support](compatibility.md) for the wire rules.

## Package responsibilities

| Package | Responsibility | Main internal dependencies |
| --- | --- | --- |
| `owscore` | Protocol identifiers, versions, errors, dimensions, and limits | Go standard library |
| `kvp` | Raw query reading, list splitting, and numeric parsing | `owscore` |
| `wms` | WMS requests, axis order, catalog, and capabilities XML | `kvp`, `owscore`, `internal/xmlutil` |
| `wmts` | WMTS requests, tile grids, REST templates, and capabilities XML | `kvp`, `owscore`, `internal/xmlutil` |
| `response` | Byte and stream payloads, headers, lengths, and close guards | Go standard library |
| `exception` | Versioned exception documents and HTTP status mapping | `owscore`, `response`, `internal/xmlutil` |
| `server` | Snapshot loading, request orchestration, callbacks, and observers | The classic protocol packages above |
| `api` | Resource catalog, capability dispatch, and OpenAPI generation | `common`, capability packages, `response` |
| `adaptertest` | Shared TCP HTTP contract tests for host adapters | Core packages and example fixtures |
| `providertest` | Features Reader contract tests against a caller fixture | `common`, `features` |

`internal/xmlutil` handles XML escaping, element pairing, and output byte limits. Each protocol encoder keeps its own versioned document structure. HTTP glue lives in `examples/`. `examples/internal/nethttp` is shared by the standard HTTP and Gin examples, while Fiber's `ogcHandler` lives in `examples/fiber3/handler.go`.

## Resource API engine details

`common` defines shared models, query basics, and safe errors. `features`, `tiles`, `maps`, `coverages`, and `processes` each define small capability interfaces and standard parameters without importing databases, renderers, or web frameworks.

`cql2` parses a bounded CQL2 Text or JSON subset into typed expressions that callers can retain. It does not evaluate filters, generate SQL, or reproject geometries. `features.Query.Filter` combines with `bbox`, `datetime`, and property filters using logical AND. Queryables come from the fields and types explicitly declared on each collection.

`tiles.WMTS` and `maps.WMS` bridge resource APIs to classic providers. They reuse the same Reader or Renderer, preserve parsed matrix, style, dimension, and axis information, and map shared error categories.

For Processes, the host injects `Validator`, `Executor`, `Submitter`, `JobReader`, `JobLister`, and `Dismisser` separately. Execution and job storage belong to external services. The protocol layer handles standard inputs, output selection, and result delivery without embedding a scheduler.

## Catalog snapshots and publication

Both [api.NewSnapshot](../api/catalog.go) and `server.NewSnapshot` validate metadata and copy maps and slices so concurrent requests cannot mutate published state. `api.NewSnapshot` also checks resource bindings, builds grid indexes, and encodes static discovery documents with validators. Sorted process IDs serve both OpenAPI generation and paging, so a page request copies only the summaries for that page.

Each request calls `CatalogProvider` once and evaluates routing, layers, styles, matrices, dimensions, and authorization against that snapshot. By default, `CollectionPaging` changes only the catalog listing representation, and lazy `CollectionMetadataProvider` loads rich metadata per page or ID while routes stay bound to the snapshot. For dynamic bindings, [resolve each ID in the host's authorized view](pagination.md#resolve-collections-on-demand). `api.AtomicCatalog` replaces the catalog and bindings together for new requests. The [combined example](../examples/ogcapi/) switches both engines together and waits for active requests to finish before closing old providers.

Reader, renderer, and callback implementations remain shared and must be safe for concurrent calls. Typed parsed requests belong to a single call.

## Response ownership and lifetime

| Stage | Owner | Required action |
| --- | --- | --- |
| Inside provider callback | Provider | Read data and build `response.Payload` |
| After callback returns | Engine | Validate media type and metadata, then build `response.Plan` |
| After `Engine.Handle` returns a plan | Host adapter | Write status, headers, and body |
| Completion, HEAD, or transfer error | Host adapter | Call `Plan.Finish` |

`response.Bytes` references a read-only byte slice. `response.Stream` wraps an `io.ReadCloser` with a shared close guard. Hold `response.Plan` by pointer.

If validation or negotiation fails before handoff, the engine closes owned content, cancels the context, and rethrows panics after cleanup. Once `Handle` returns a plan, the host owns completion. `Plan.Finish` closes the body, records transfer and close results, cancels the context, and releases admission capacity. Calling `Finish` a second time cannot release the same slot again. `Plan.BindLifetime` keeps internal cleanup protected even if a host overrides or panics in `OnFinish`.

## Timeouts, concurrency, and observation

`Config.Timeout` in `server` covers catalog lookup, business callbacks, and normal body reads. A zero value inherits parent cancellation. Protocol exception documents use a separate 1 second read window derived from the parent request. The host sets network write deadlines, and external readers must honor context cancellation.

Admission capacity is acquired when a request enters and returned in `Plan.Finish`, covering the full streaming lifetime. Internal atomic counters do not build a waiter queue. Immutable snapshots, pre-encoded metadata, and matrix indexes keep allocations low on the hot path.

The `server` observer runs synchronously. A request that reaches protocol handling, such as a successful GetTile, reports `start` → `business` → `handoff` → `finish`. An admitted request that returns a plan before dispatch, such as a 405 response, reports `start` → `handoff` → `finish`. When capacity is exhausted the only event is `reject`.

`ProtocolError` records the protocol outcome, `Error` records processing or transport errors, and `BytesRead` counts payload bytes read by the server and handed to the transport.

See [HTTP integration](adapter-guide.md), [conditional responses](conditional-responses.md), [concurrency limits](high-concurrency.md), and [package boundaries](public-api.md).
