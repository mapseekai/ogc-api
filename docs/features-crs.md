# Configure coordinate systems for Features

English · [简体中文](features-crs.zh-CN.md) · [Documentation](README.md)

Use this guide to enable [OGC API Features Part 2 1.0.1](https://docs.ogc.org/is/18-058r1/18-058r1.html) for each collection that transforms coordinates. Your `Reader` performs reprojection, vertical datum transforms, and geometry filtering. This library parses requests, checks capabilities, and builds responses.

## Enable CRS per collection

When `features.Options.CRS` is nil, the collection keeps Part 1 behavior. It rejects `crs` and `bbox-crs`, and it does not infer support from WMS, Maps, or Coverages.

```go
package application

import (
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func CoordinateOptions() features.Options {
	wgs84, _ := common.CRSByURI(common.CRS84)
	latitudeFirst, _ := common.CRSByURI("http://www.opengis.net/def/crs/EPSG/0/4326")
	mercator, _ := common.CRSByURI("http://www.opengis.net/def/crs/EPSG/0/3857")
	return features.Options{CRS: &features.CRSOptions{
		Supported:  []common.CRS{mercator, wgs84, latitudeFirst},
		DefaultCRS: common.CRS84, // Choose the default independently of the storage CRS.
	}}
}
```

Pass the result as `features.Service.Options`. `common.CRSByURI` recognizes only the exact standard HTTP URIs for CRS84, CRS84h, EPSG 4326, EPSG 4979, and EPSG 3857. It returns false for any other URI and does not enable collection support by itself. For other coordinate systems, supply `common.CRS` with `URI`, `AxisOrder`, `Dimensions`, and `Geographic`. The library does not parse numeric SRIDs, short names, URNs, or HTTPS aliases. Every URI must be a safe absolute ASCII URI without credentials, fragments, invalid escapes, or control characters.

The parser supports 2D and 3D coordinates with horizontal XY or YX axis order. The third axis keeps its height or depth semantics. `Geographic` marks degree-based longitude and latitude. For non-geographic coordinates, the library checks only finite numbers, dimensions, and ordered bounds. It does not apply degree bounds or Mercator clamping. Your backend checks projection validity areas. Known standard URIs reject mismatched axis order or dimensions.

## Choose the coordinate system for each input

Each parameter applies to one input or output role and never overrides another.

| Parameter | Reader field | Effect | Default |
| --- | --- | --- | --- |
| `bbox-crs` | `Query.BBoxCRS` | Interprets native axis order and dimensions of `bbox`. | CRS84 for 4 numbers, CRS84h for 6 |
| `crs` | `Query.OutputCRS` | Selects the CRS for every geometry-valued output property on items and single-item reads. | CRS84 unless `DefaultCRS` is CRS84h |
| `filter-crs` | `Filter.CRSDefinition` and geometry node `CRSDefinition` | Interprets CQL2 geometry literals without changing `bbox` or output. | CRS84 or CRS84h by literal dimension |

`DefaultCRS` must be CRS84 or CRS84h. Omitting it selects CRS84. You cannot set a projected CRS as the implicit GeoJSON default, and `storageCrs` never changes the default output.

Omitting `bbox-crs` interprets four numbers as CRS84 and six numbers as CRS84h, regardless of output CRS. Keeping Part 1 six-number parsing does not imply 3D output or vertical transformation. Your `Reader` must handle height constraints and must not assume a missing Z value equals 0. An explicit `bbox-crs` must appear in `Supported` and match the `bbox` dimension. Passing `bbox-crs` without `bbox` returns 400. Projected axes must be ordered. Only a geographic longitude axis may wrap across the antimeridian.

EPSG:4326 uses latitude then longitude, so the world box is `-90,-180,90,180`. The order `-180,-90,180,90` belongs to CRS84. EPSG:4979 uses latitude, longitude, and ellipsoidal height. CRS84h uses longitude, latitude, and ellipsoidal height.

For Part 3 filtering, declare extra filter coordinate systems in `FilterOptions.AdditionalCRS`. Each entry must also appear in the collection `Supported` list. Output or `bbox` support does not imply CQL2 evaluation support. Omitting `filter-crs` uses CRS84 or CRS84h per literal instead of inheriting `bbox-crs` or `crs`. Standalone `cql2.Options` with a non-default CRS requires matching `CRS` and `CRSDefinition` values. Exact coordinate numbers stay free of `float64` conversion, axis swaps, and reprojection.

Unknown, empty, invalid, duplicate, or unsupported parameters return 400. The library decodes each URL query once. Single-item routes accept only `f` and enabled `crs`, and they reject `bbox`, `bbox-crs`, filter, and paging parameters.

This example selects a box around Paris in latitude-first EPSG:4326 and requests projected coordinates in meters from a collection configured as above.

```sh
curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'bbox=48.8,2.2,48.9,2.4' \
  --data-urlencode 'bbox-crs=http://www.opengis.net/def/crs/EPSG/0/4326' \
  --data-urlencode 'crs=http://www.opengis.net/def/crs/EPSG/0/3857'
```

## Return the actual CRS

1. Transform every geometry-valued property and bounding box before you return a result. Do not transform only the top-level `geometry` field.
2. Set `Page.CRS` on every list response, including empty pages. An iterator may omit `Feature.CRS`, in which case the encoder uses `Page.CRS`. A conflicting item CRS ends the stream.
3. Set `Feature.CRS` on every single-item response. The engine checks that the returned definition matches the request before sending 200. A missing or mismatched definition is a provider error. Keep closing and canceling failed pages as usual.
4. Check for `Content-Crs: <URI>` on successful items, single-item, default, and HEAD responses. Errors after streaming starts are recorded through `Plan.Finish` without rewriting the committed status.

`Feature.CRS` carries `json:"-"`, so GeoJSON output never includes a custom `crs` member. With a declared CRS the encoder rejects any geometry-level `crs` member, including a matching value or `null`, even in nested collections. A property named `crs` is ordinary application data. Part 2 validation checks top-level geometry structure, finite numbers, axis bounds, dimensions, and `bbox`, not topology or transform math. Under [Part 2 §6.3.3.2](https://docs.ogc.org/is/18-058r1/18-058r1.html#_output_format_considerations), an explicit `crs` parameter establishes a GeoJSON prior arrangement. Clients must interpret coordinates in the native axis order named by `Content-Crs`. Expose `Content-Crs` in CORS configurations when browsers read responses cross-origin.

`self` and `next` links preserve `crs`, `bbox-crs`, `filter-crs`, filter parameters, and format parameters. Metadata collection links do not inherit feature query parameters. Requests and ASTs do not use shared object pools, so callers may retain them. Snapshots copy `Supported`, `AdditionalCRS`, and epoch pointers.

## Publish discovery metadata and conformance

The snapshot writes the full `Supported` list to every collection and matches the list entry with the single-collection response. If the host sets `Metadata.CRS`, it must match the configured capability. The library publishes complete local lists instead of a global `#/crs` reference.

Set `common.Collection.StorageCRS` only when every feature shares one storage CRS, and include that CRS in `Supported`. Omit it for mixed or unknown storage. For dynamic coordinate systems, you may set `StorageCRSCoordinateEpoch` to a finite decimal Gregorian year when `StorageCRS` is present. That field is descriptive metadata, not a request transform directive.

`features.CRSConformance` holds the Part 2 server conformance URI. Configuring the parser does not declare conformance automatically. After verifying your `Reader`, add `features.CRSConformance` to `Catalog.ConformsTo` and configure an explicit CRS policy on every Features collection. This flag asserts deployment compliance. It is not OGC certification.

## Verify coordinate handling

Requirement paths below use the `/req/crs/` prefix.

| Requirement | Contract | Evidence |
| --- | --- | --- |
| 1 `crs-uri` and rec 1 | Safe absolute URI with explicit axis info and no registry fetches | [CRS tests](../common/crs_test.go) |
| 2 `fc-md-crs-list` A and B | Complete collection list including default output CRS | [Features CRS tests](../features/crs_test.go), [Snapshot tests](../api/catalog_test.go) |
| 3 `fc-md-storageCrs` and rec 2 | Host-declared storage CRS and optional epoch | [Snapshot tests](../api/catalog_test.go), test backend |
| 4 `fc-md-storageCrs-valid-value` | Storage CRS must belong to `Supported` | [Snapshot tests](../api/catalog_test.go) |
| 5 `fc-md-crs-list-global` | Not applicable because no global list or reference is published | [Snapshot tests](../api/catalog_test.go), this guide |
| 6 `fc-bbox-crs-definition` | `bbox-crs` on items route and OpenAPI only | [Features CRS tests](../features/crs_test.go), [OpenAPI tests](../api/openapi_test.go) |
| 7 `fc-bbox-crs-valid-value` | Per-collection allowlist. Empty, unknown, or duplicate values return 400 before calling `Reader` | [Engine tests](../api/features_test.go) |
| 8 `fc-bbox-crs-valid-default-value` | 4 or 6 values default to CRS84 or CRS84h | [Features CRS tests](../features/crs_test.go) |
| 9 `fc-bbox-crs-action` | Native bbox and typed CRS passed to `Reader`. Test backend transforms before filtering | [CITE fixture tests](../test/citefeatures/main_test.go) |
| 10 `fc-crs-definition` | `crs` on items and item routes, with a strict item parameter set | [Features CRS tests](../features/crs_test.go), [OpenAPI tests](../api/openapi_test.go) |
| 11 `fc-crs-valid-value` | Per-collection allowlist. Input and output remain independent | [Engine tests](../api/features_test.go) |
| 12 `fc-crs-default-value` | Defaults to CRS84 or CRS84h, not the first item or `storageCrs` | [Features CRS tests](../features/crs_test.go), live HTTP |
| 13 `fc-crs-action` | Backend transforms all geometry values and returns matching CRS | [Engine tests](../api/features_test.go), live HTTP |
| 14 `geojson` | Prior arrangement for explicit non-default requests, with no custom `crs` member | [Geometry tests](../features/geometry_test.go), [Engine tests](../api/features_test.go) |
| 15 `ogc-crs-header` | `Content-Crs` on items, item, default, and HEAD responses | [Engine tests](../api/features_test.go), live HTTP |
| 16 `ogc-crs-header-value` | Angle-bracketed URI. Invalid raw input is never echoed | [Engine tests](../api/features_test.go), [CRS tests](../common/crs_test.go) |
| Part 3 interaction | Independent filter CRS list, exact native AST, AND semantics | [CQL2 geometry tests](../cql2/geometry_test.go), [Features CRS tests](../features/crs_test.go), [Engine tests](../api/features_test.go) |
| Lifecycle and regression | Retained requests, parallel snapshots, error close paths, legacy protocol invariance | [Engine tests](../api/features_test.go), [Stream tests](../features/stream_test.go) |

Run the unit, race, consumer, fuzz, and benchmark checks:

```sh
go test -race ./common ./features ./cql2 ./api ./test/citefeatures
./scripts/check.sh --consumers
go test -run='^$' -fuzz='^FuzzCRSQuery$' -fuzztime=5s -parallel=2 ./features
go test -run='^$' -bench=BenchmarkCRS -benchmem ./features
```

`go run ./test/citefeatures` listens on `127.0.0.1:18090` by default. The root API serves 2D global points and region data stored in EPSG:3857. `/three-dimensional/` serves EPSG:4979 data with varied heights. Both declare Part 2 capabilities and do not declare Part 3 or CQL2 conformance. Projection formulas stay in the test command rather than the library. Automated harness runs bind a dynamic loopback port, publish nonce, PID, and source revision readiness metadata, and check child liveness.

Independent tests cover known [PROJ Web Mercator](https://proj.org/en/stable/operations/projections/webmerc.html) coordinates, EPSG:4326 axis order, EPSG:3857 forward and inverse transforms, secondary geometry properties, bbox inclusion and exclusion, antimeridian wrapping, 3D heights, preserving missing Z values, and pagination links. They do not replace the official ETS.

For the official ETS 1.9 suite (commit `e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`), download the AIO JAR from Maven Central, start the fixture, wait for readiness in the same shell, and run both APIs. See [CITE setup](cite.md) for JAR preparation and deployment details.

```sh
python3 test/citefeatures/run_ets.py --jar PATH_TO_OFFICIAL_1.9_AIO \
  --iut http://127.0.0.1:18090/ --output .artifacts/cite-features-2d
python3 test/citefeatures/run_ets.py --jar PATH_TO_OFFICIAL_1.9_AIO \
  --iut http://127.0.0.1:18090/three-dimensional/ --output .artifacts/cite-features-3d
```

The runner checks the JAR SHA-256, keeps XML, HTML, EARL, commands, failures, and skips, and exits nonzero on assertion failure. Do not abort the second API run early under `set -e`. Record both results separately.

The original ETS 1.9 AIO has resource-packaging conflicts that skip axis swapping on the EPSG:4326 world bbox and omit EPSG:4979 entries. Using a standard classpath or TEAM Engine ordering removes those packaging errors, though executor gaps remain for six-number extent limits, EPSG:4979 axis and Z handling, and unasserted coordinate equality checks. Keep original unfavorable results intact. Do not weaken axis rules, delete data, fabricate extents, or label a patched ETS as official. See [release evidence](release-v0.1.0-rc.1.md) for the differences between the 2D and 3D runs.

## Next steps

- [Filter features with CQL2](features-filtering.md) to configure `FilterOptions.AdditionalCRS` and queryables.
- [Page through features and catalogs](pagination.md) to confirm CRS parameters survive `self` and `next` links.
- [Run OGC conformance tests](cite.md) for CITE fixture and harness instructions.
