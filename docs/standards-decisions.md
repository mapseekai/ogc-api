# Protocol decisions and sources

English · [简体中文](standards-decisions.zh-CN.md) · [Documentation](README.md)

This page records the specifications behind `ogc-api`, the wire rules that keep each protocol unambiguous, and the upstream references used during design. See [protocol support](compatibility.md) for the exact version matrix.

## WMS and WMTS specifications

Operation and exception rules follow the published [WMS](https://www.ogc.org/standards/wms/) and [WMTS](https://www.ogc.org/standards/wmts/) specifications.

| Service | OGC document |
| --- | --- |
| WMS 1.0.0 | 00-028 |
| WMS 1.1.0 | 01-047r2 |
| WMS 1.1.1 | 01-068r3 |
| WMS 1.3.0 | 06-042 |
| WMTS 1.0.0 | 07-057r7 |

## Wire values, axes, and capabilities

- **Parameters and lists.** Parameter names use ASCII case folding, while layer, style, and matrix identifiers retain their original case. `kvp.Params` preserves the raw query so callers can inspect single values, lists, and complete sets. Lists split on literal commas before URL decoding so `LAYERS=a%2Cb,c` parses as `a,b` and `c`. `ListLimit` rejects oversized lists before allocating elements, and style lists keep empty positions. See [kvp/params.go](../kvp/params.go) and [wms/request.go](../wms/request.go).
- **Axes and bounding boxes.** `WireBBox` keeps the request order, `Bounds` keeps the interpreted XY extent, and `Normalized` records conversion state. WMS 1.3.0 takes axis order from the CRS (`EPSG:4326` uses latitude then longitude; `CRS:84` uses longitude then latitude). Earlier releases use the legacy XY order. Extend two-dimensional axis definitions through `Catalog.Axes`.
- **WMTS matrices.** `TileMatrix` identifiers remain strings. Tile coordinates are validated against matrix dimensions and layer `Limits`, while query pixels are validated against tile dimensions. Request validation and REST resource advertisement share the same functions in [wmts/catalog.go](../wmts/catalog.go).
- **Capabilities and versions.** WMS `GetCapabilities` negotiates numeric versions, while content operations parse the explicit version. WMTS `GetCapabilities` handles `AcceptVersions` and `Sections`. WMS 1.1.1 emits `Dimension` and `Extent` elements (with `default` and `nearestValue`), whereas WMS 1.3.0 uses its `Dimension` attributes. Advertised REST URLs come from the same templates that match incoming requests. See [wms/capabilities.go](../wms/capabilities.go), [wmts/capabilities.go](../wmts/capabilities.go), and [wmts/rest.go](../wmts/rest.go).

## Exceptions and responses

WMS 1.0.0 uses `WMTException` for `EXCEPTIONS=WMS_XML`. WMS 1.1.x and 1.3.0 use versioned `ServiceExceptionReport` documents, and WMTS uses OWS `ExceptionReport`. The encoder selects XML structure and HTTP status from the protocol, version, and binding.

`owscore.Error` separates client-facing messages from internal causes, and `Plan.ProtocolError` records the protocol outcome. Providers return a `response.Payload`, the engine builds a `response.Plan`, and the host calls `Finish` once to close resources and trigger completion callbacks. Exception documents read with an independent 1 second window that still honors parent cancellation. See [exception/encode.go](../exception/encode.go), [response/plan.go](../response/plan.go), and [server/engine.go](../server/engine.go).

## Resource API decisions

| Source | Decision |
| --- | --- |
| [Common 1.0](https://docs.ogc.org/is/19-072/19-072.html) | Generate links and discovery documents from the authorized snapshot. Use `/conf/landing-page` and full OGC relation URIs for `conformance`. |
| [Features 1.0.1](https://docs.ogc.org/is/17-069r4/17-069r4.html) | Cap excessive positive `limit` values under `/req/core/fc-limit-response-1` instead of returning an error. Accept four or six `bbox` coordinates. Include the short `conformance` relation alongside Common's full URI in combined services. |
| [Features Part 2](features-crs.md) | Keep `bbox` interpretation independent of the output CRS. |
| [Features Part 3](features-filtering.md) | Parse a bounded CQL2 subset into typed expressions. The provider evaluates predicates. |
| [Tiles 1.0](https://docs.ogc.org/is/20-057/20-057.html) | Publish regular collection grids with explicit limits. |
| [Maps 1.0](https://docs.ogc.org/is/20-058/20-058.html) | Let the renderer derive a missing width or height while preserving aspect ratio. |
| [Coverages draft](https://docs.ogc.org/DRAFTS/19-087.html) | Pin the read subset to 19-087, version 1.0.0rc4, instead of tracking mutable drafts automatically. |
| [Processes 1.0](https://docs.ogc.org/is/18-062r2/18-062r2.html) | Default to raw output. Negotiate async execution with `Prefer`. Return 201 on submission and `result-not-ready` for unfinished results. |

Consult the [Processes schemas](https://schemas.opengis.net/ogcapi/processes/part1/1.0/openapi/schemas/) for document shapes and [conditional reads](conditional-responses.md) for HTTP caching semantics. See [the WMTS suite discrepancy](cite-results-2026-10-15.md) for the distinction between out-of-range tiles and out-of-range pixels (`PointIJOutOfRange`).

## Local XML validation

Run `make schema` to check XML fixtures offline. `scripts/validate_xml.py` uses a local XML catalog and `xmllint --nonet` against the pinned schemas and DTDs listed in [schemas.lock.json](schemas.lock.json). WMS 1.0.0 exceptions check XML well-formedness; the remaining fixtures validate against their versioned DTD or XSD across 14 golden XML documents (standard capabilities, dimensional capabilities, and exceptions). Well-formed XML alone does not prove protocol compliance.

## Implementation references

| Project | What was compared |
| --- | --- |
| [MapProxy](https://github.com/mapproxy/mapproxy) | Legacy WMS versions, request rules, WMTS paths, and XML layout |
| [go-tileproxy](https://github.com/flywave/go-tileproxy) | Go request models and WMS and WMTS operation handling |
| [ogc-osgeo](https://github.com/flywave/ogc-osgeo) | OGC XML and CRS identifier types |
| [ogc-specifications](https://github.com/PDOK/ogc-specifications) | Protocol structures and parameter parsing |

For resource APIs, the design borrows protocol separation from pygeoapi and typed capability splitting from GeoRust `ogcapi`, without copying database drivers or built-in schedulers. Upstream commits and file SHA-256 digests are pinned in [references.lock.json](references.lock.json). The core module relies solely on the Go standard library, verified with `goimports`, Staticcheck, `go vet`, and race tests.
