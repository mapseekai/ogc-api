# Protocol support

English · [简体中文](compatibility.zh-CN.md) · [Documentation](README.md)

The matrix describes implemented operations. Check [known issues](../KNOWN_ISSUES.md) for test coverage and deployment limits.

The tables in this guide and the [project README](../README.md) use [compatibility.json](compatibility.json). See [conformance results](cite-results-2026-10-15.md) for independent test coverage.

<!-- compatibility:start -->

| Service | Version | Supported operations |
| --- | --- | --- |
| WMS GetCapabilities / GetMap / GetFeatureInfo | 1.0.0, 1.1.0, 1.1.1, 1.3.0 | GET with key-value pairs, XML capabilities and exceptions |
| WMTS GetCapabilities / GetTile / GetFeatureInfo | 1.0.0 | KVP and REST, tile grids and limits |
| WFS GetCapabilities / DescribeFeatureType / GetFeature | 2.0.0, read-only | GET KVP and POST XML, GML 3.2, GeoJSON, ResourceId and scalar comparisons |
| WCS GetCapabilities / DescribeCoverage / GetCoverage | 1.0.0, GET KVP | Native-CRS windows on north-up grids and host-encoded GeoTIFF |
| OGC API Common | 1.0 | JSON discovery and an OpenAPI 3.0.3 description |
| OGC API Features | Part 1, 1.0.1 | Read-only GeoJSON, bbox, datetime, property filters, capped limits, cursors, optional offsets and collection paging |
| OGC API Features CRS | Part 2, 1.0.1 | Opt-in native axes, separate bbox and output CRS, Content-Crs. The Reader transforms coordinates. |
| OGC API Features Filtering | Part 3, 1.0 | CQL2 Text and JSON subset, typed expressions and queryables. The Reader evaluates filters. |
| OGC API Tiles | Part 1, 1.0 | Collection tiles, regular grids, limits and a shared WMTS backend |
| OGC API Maps | 1.0 | Dataset and collection maps, layer selection, size limits and a shared WMS renderer |
| OGC API Coverages | 19-087, 1.0.0rc4 draft | Read, subset axes, select fields, inspect domain, range and schema |
| OGC API Processes | Part 1, 1.0 | Synchronous and asynchronous execution, raw, document and multipart results, external jobs |
| net/http | Standard library | examples/nethttp and real HTTP tests |
| Fiber | 3.5.0 | examples/fiber3 and deferred streaming tests |
| Gin | 1.12.0 | examples/gin with the standard HTTP handler |

<!-- compatibility:end -->

## WMS requests

| Version | Map parameters | Feature info pixel | EPSG:4326 box order |
| --- | --- | --- | --- |
| 1.0.0 | `WMTVER`, `REQUEST=map`, legacy formats | `X`, `Y` | Longitude, latitude |
| 1.1.0 and 1.1.1 | `SRS` | `X`, `Y` | Longitude, latitude |
| 1.3.0 | `CRS` | `I`, `J` | Latitude, longitude |

`GetCapabilities` negotiates numeric versions. Content requests use the specified version. `VERSION` takes precedence over `WMTVER`. Version 1.1.1 also accepts `map` and `feature_info`.

For WMS 1.3.0, `CRS:84` uses longitude first. [The parser](../wms/request.go) keeps the original order in `WireBBox` and the XY extent in `Bounds`. Check `Normalized` before using `Bounds`. Supply other two-dimensional axis definitions through `Catalog.Axes`. Give `Layer.BoundingBoxes` XY coordinates for each projected CRS because the library does not reproject coordinates implicitly. The encoder writes the version-specific axis order. The root layer advertises shared systems and the combined geographic extent.

Split layer and style lists on literal commas before decoding. An encoded `%2C` belongs to the identifier. Preserve empty style positions. Parameter names use ASCII case folding, and values retain their case.

## WMTS requests

`GetCapabilities` accepts `AcceptVersions`, `Sections`, `AcceptFormats`, and `UpdateSequence`. The server accepts `all` as an alias for `All`. Other section names use the standard spelling.

Matrix identifiers are strings. Validate row and column against matrix dimensions and layer limits. Validate pixel positions against tile dimensions. For KVP `GetFeatureInfo`, send both the original tile `FORMAT` and `INFOFORMAT`.

[REST templates](../wmts/rest.go) allow one placeholder per segment with a fixed prefix or suffix. Declare fixed formats in `Fixed` and extra dimensions in `Dimensions`. Query values must agree with path values. Pass `Accept` to `server.Input.Accept` for negotiation so REST requests return 406 and `Vary` correctly. `Router.Resources` uses the same templates and full catalog to match requests and advertise URLs.

## Dimensions

Use names such as `Time` or `Elevation`, and avoid reserved protocol parameters. Declare defaults, allowed values, and support for `current`. WMTS accepts `default` and selects one value per dimension. Read the result from `TileRequest.Dimensions`.

For WMS, configure `Dimension.Validate` to interpret intervals, multiple values, or nearest matches. Dimension XML varies by version. Select 1.1.0, 1.1.1, or 1.3.0 with `wms.Options.Versions`.

## Default WMS and WMTS limits

Zero fields in `owscore.Limits` select these defaults from [owscore/types.go](../owscore/types.go).

| Field | Default |
| --- | ---: |
| `MaxQueryBytes` | 65,536 |
| `MaxPathBytes` | 16,384 |
| `MaxParameters` | 256 |
| `MaxLayers` | 64 |
| `MaxImageWidth` and `MaxImageHeight` | 8,192 pixels each |
| `MaxImagePixels` | 16,777,216 |
| `MaxCapabilitiesBytes` | 8,388,608 |

The parser checks counts for `LAYERS`, `STYLES`, and `QUERY_LAYERS` before allocating list elements.

## Exceptions and resource APIs

WMS 1.0.0 returns `WMTException` for `EXCEPTIONS=WMS_XML`. Its default image exception path can return an empty body. Later versions use `ServiceExceptionReport`. WMTS uses an OWS `ExceptionReport` with status codes specific to the operation and binding.

Resource APIs use JSON problems and negotiate `application/json` or `application/problem+json` (defaulting to the latter with `Vary: Accept`). Exact scope notes apply to each standard:

- Common covers resource discovery, JSON, caching, and OpenAPI generation. OpenAPI output is tracked separately from full OAS conformance.
- Features covers read-only Part 1 (1.0.1) queries with four- or six-value bounding boxes, datetime intersection, property filters, and capped limits. Cursors are an extension. Per-collection opt-in profiles expose the bounded Part 3 CQL2 subset and Part 2 multi-CRS metadata, while the Reader evaluates filters and transforms coordinates.
- Tiles covers collection tiles on regular two-dimensional grids with string matrix IDs, independent tile pixel sizes, and matrix limits. Variable matrix widths and dynamic retiling are out of scope.
- Maps covers dataset and collection maps when `Catalog.Map` is enabled, with ordered `collections` selection, bounding boxes, and scaling parameters. The default `CRS84` map omits the optional `Content-Crs` header, while other CRSes emit angle-bracketed URIs. Discovery links negotiate representations through `Accept`, and the legacy `f` parameter still works.
- Coverages covers the 19-087 1.0.0rc4 draft read subset, axis subsets, field selection, schema, and paired CIS `DomainSet` and `RangeType` resources. Development suite passes do not represent formal certification.
- Processes covers execution documents, synchronous and asynchronous modes (requiring an external `JobReader`), raw, document, and multipart outputs, result references, and cursor-based job listings. Callbacks, full job filtering, and automatic fetching of remote input references are out of scope. Raw multi-output requests return `multipart/related` per Part 1 requirement 29 regardless of the outer `Accept` header.

See the [route reference](ogc-api.md), [CRS rules](features-crs.md), [CQL2 subset](features-filtering.md), [pagination extensions](pagination.md), and [conditional responses](conditional-responses.md).

## Read-only WFS and WCS

Build a separate endpoint for each authorized catalog. Both packages return a response plan. Finish the plan after sending the body or abandoning the transfer.

| Endpoint | Host contract | Scope |
| --- | --- | --- |
| [wfs.New](../wfs/engine.go) | Declare the application namespace, collections, and fields. The Reader evaluates the selection and returns a page with a total. | One feature type per GetFeature query. Use CRS84 or CRS84h coordinates. Send zero features for hits. |
| [wcs.New](../wcs/service.go) | Publish a native grid and formats. The Reader reads, resamples, and encodes the requested window. | Two-dimensional north-up grids. Use longitude first for EPSG:4326. Choose `WIDTH` and `HEIGHT` or `RESX` and `RESY`. |

WFS maps reserved and invalid field names with `wfs.XMLName`. Reverse the mapping with `wfs.OriginalName`. Reader callbacks use original names. Keep feature IDs stable across pages. WCS accepts a window with positive overlap. Fill cells outside the coverage with no-data.

WFS `Timestamp` fields accept RFC 3339 instants with uppercase `T` and `Z` or a numeric UTC offset. Fractional digits beyond nanoseconds must be zero. An unrepresentable comparison literal returns 400. An unrepresentable Reader value returns 500 for both GML and GeoJSON. The engine writes valid instants in UTC.

Run `OGC_TEST_GDAL=1 go test -count=1 ./wfs ./wcs` with `ogrinfo`, `gdal_create`, and `gdalinfo` installed to verify paged WFS reads over loopback HTTP and a GeoTIFF round trip.

## WMS and WMTS publication options

Call `EncodeCapabilitiesWithMetadata` in each protocol package. In WMS, select `NamedRootLayer` for a single 1.3.0 layer. Use `OnlineResource` for the service URL and `OperationEndpoints` for request URLs. In WMTS, set `WGS84Bounds` per layer. Each supplied `MatrixOrder` lists all IDs in one matrix set exactly once. Limits follow the same order.

Use `kvp.FromValues` for decoded multivalues or `kvp.FromDecoded` for pre-split lists with literal commas. Bound raw input before decoding. Pass the result to `ParseParamsWithPolicy`. For raw input, use `ParseWithPolicy`. The zero policy retains the original parsing rules. Use `exception.EncodeWithPolicy` to customize the report version, public fields, response media type, and HTTP status.

For the managed server, use `server.NewWithOptions` to bind parsing rules, WMS metadata, and exception policies. Set WMTS publication metadata with `server.NewSnapshotWithWMTSMetadata`. Pass a decoded `kvp.Params` to `Engine.HandleParams`.

Managed WMS discovery requires GetMap whenever GetCapabilities is enabled. WMTS can use `IgnoreEmptyAcceptLists` to ignore a single empty `ACCEPTVERSIONS` or `ACCEPTFORMATS` value. Duplicates still fail.
