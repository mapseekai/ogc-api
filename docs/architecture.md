# How a request reaches a provider

English · [简体中文](architecture.zh-CN.md) · [Documentation](README.md)

The host authenticates the caller, selects a trusted scope, and keeps the connection open. The engine loads one snapshot for that scope. A provider handles data access or rendering. The host owns the response until it calls `Finish`.

## Two entry points

| Entry point | What the engine resolves | Provider boundary |
| --- | --- | --- |
| [api.Engine](../api/engine.go) | Resource path, query, representation, and collection capabilities | Reader, renderer, or process service bound to the snapshot |
| [server.Engine](../server/) | WMS or WMTS version, operation, layer, style, and matrix | `server.Handlers` bound to the engine |

For resource requests, the engine strips the deployment prefix, splits the path, then decodes each segment once. An escaped slash stays inside its ID. Dynamic directories take precedence over cached documents. The dispatcher checks the complete path before the method. For example, `/collections/roads/map/extra` returns 404 without calling either renderer. POST to a valid map returns 405.

For WMS and WMTS, `kvp` preserves encoded separators and empty positions. Protocol packages interpret version-specific parameters, axes, grid limits, and dimensions. They encode capabilities and exceptions with bounded XML helpers. [Protocol support](compatibility.md) lists the wire rules.

## What changes when you publish

[NewSnapshot](../api/catalog.go) copies metadata, checks bindings, builds grid indexes, and encodes static discovery documents with validators. The sorted process IDs serve both OpenAPI generation and paging. A request copies only the summaries for that page.

By default, a snapshot fixes the visible IDs and routes. For dynamic bindings, [resolve each ID in the host's authorized view](pagination.md#resolve-collections-on-demand). It does not freeze the underlying database. A lazy directory provider must use the same visibility rules as the snapshot. Reader and renderer implementations remain shared and must support concurrent calls.

`api.AtomicCatalog` publishes a replacement for new requests. The [combined example](../examples/ogcapi/) switches both engines together and waits for old requests to finish before closing their providers.

## Who closes the body

The provider hands a `response.Payload` to the engine. If validation or negotiation fails, the engine releases owned content. Once `Handle` returns a plan, the transport owns completion. `Plan.Finish` closes the body, records the result, cancels the context, and releases admission capacity. A second call cannot release the same capacity again.

See [HTTP integration](adapter-guide.md), [concurrency limits](high-concurrency.md), and [package boundaries](public-api.md).
