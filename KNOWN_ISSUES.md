# Known issues in v0.2.7

English · [简体中文](KNOWN_ISSUES.zh-CN.md) · [Release notes](docs/release-v0.2.7.md)

Use the [protocol matrix](docs/compatibility.md) to select operations. The suite results below are historical. The release checks exercise the Go library and examples. They do not certify an OGC service.

## Upgrading process jobs from v0.2.0

These three code defects are fixed in v0.2.1. This section applies only while running v0.2.0 or repairing job records saved by v0.2.0.

Send `Accept: application/json` when dismissing a job. A server running v0.2.0 can dismiss a job even when the client excludes plain JSON. Check the job status before retrying. Keep the default 8 MiB document limit or set a practical limit below `math.MaxInt` on 64-bit hosts to avoid empty streamed values.

If your store serializes `processes.Execute` with `encoding/json`, v0.2.0 drops an explicit `"outputs":{}`. Record the original request separately if clients select no outputs. See the [v0.2.1 fixes and migration steps](docs/release-v0.2.1.md) before updating your store.

## WMTS tile limits in capabilities

The encoder omits limits that expose every tile in a matrix set. For restricted sets, the WMTS 1.0 schema requires positive maximum row and column indices. Encoding `Contents` fails if either maximum is zero. Generate capabilities with your actual catalog before rollout and keep access limits intact. Tile requests still enforce the exact catalog ranges.

## WFS and WCS interoperability

The GDAL fixtures exercise WFS paging and a GeoTIFF round trip. Check the mapping of field names, feature IDs, and coordinate dimensions with your client. For WCS, verify the native grid, pixel alignment, and no-data values with your own raster reader. These profiles have no official ETS result.

## WMTS feature information

A client requesting an out-of-range pixel in a KVP `GetFeatureInfo` request receives HTTP 400, `PointIJOutOfRange`, and the offending `I` or `J` locator. WMTS 1.0 (07-057r7, Table 26 and A.3.6.4) distinguishes an invalid pixel from an unavailable tile. ETS 1.11 expects `TileOutOfRange` for the two pixel cases.

For a 256 by 256 tile, keep both indices between 0 and 255. Check the actual matrix dimensions for other grids. Handle pixel and tile errors separately. To reproduce the boundary cases in a checkout, run the following command.

```sh
go test -count=1 ./server -run '^TestWMTSFeatureInfoPixelBounds$' -v
```

The [October 15 report](docs/cite-results-2026-10-15.md) records 91 passes, 2 direct failures, 13 skips, 3 inherited failures, and 9 CONTINUE outcomes. The corresponding REST cases passed. [Upstream issue 99](https://github.com/opengeospatial/ets-wmts10/issues/99) and [proposed correction 100](https://github.com/opengeospatial/ets-wmts10/pull/100) remained open on December 19, 2026. Retest both KVP assertions with a corrected upstream suite before closing this issue.

## Features and coordinate systems

The official Features 1.9 runs for Parts 1 and 2 produced different results with different packaging. Counts are passes / failures / skips.

| Runner | 2D | 3D |
| --- | --- | --- |
| TEAM Engine classpath | 249 / 0 / 5 | 87 / 3 / 10 |
| Official all-in-one JAR | 248 / 1 / 5 | 85 / 5 / 10 |

The classpath run avoided a packaging conflict. Questions about six-value extents and 3D numeric checks remain. The [comparison with a modified local suite](docs/release-v0.1.0-rc.1.md#features-suite-comparison) preserves the original failures. No official Part 3 pass is recorded.

Before enabling an extra CRS, verify axis order, bounding boxes, transformed coordinates, and `Content-Crs` with known data on your deployment. Include a box that returns features. The Reader performs the transformation and evaluates filters. See [CRS configuration](docs/features-crs.md) and [CQL2 support](docs/features-filtering.md). Record the exact runner and fixtures when repeating these tests.

## Other coverage limits

Maps and Coverages used development suites. Coverage reads target a subset of draft 19-087 / 1.0.0rc4. Check image content, grid alignment, and returned values with your own backend. The examples use synthetic data. The standalone Gin, Fiber, and net/http demos serve fixed images. Use the [combined demo](README.md#run-the-sample-service) to exercise requested map dimensions.

The [historical reports](docs/cite-results-2026-10-15.md) also list skips and earlier WMS recommended-metadata findings. Keep those separate from the required test groups. For deployment testing, follow the [CITE guide](docs/cite.md).
