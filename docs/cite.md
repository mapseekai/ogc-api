# Run OGC conformance tests

English · [简体中文](cite.zh-CN.md) · [Documentation](README.md)

Read the [release policy](release-policy.md) and [known issues](../KNOWN_ISSUES.md) before interpreting historical results. Certification applies to a deployed service, including its adapters, providers, and data.

Use a dedicated deployment with fixed public URLs and test data that the [OGC CITE platform](https://cite.opengeospatial.org/) can reach. Record the product commit, suite version, runtime, data revision, enabled conformance classes, and raw reports for every run.

Note these historical limits when citing past runs:

- The October 14 to 15, 2026 [conformance record](cite-results-2026-10-15.md) predates v0.1.0 and used `8a8ff6146747b928a93accab61d1c2c3c250f6ee` with local changes. It retains 2 direct failures, 13 skips, 3 inherited failures, and 9 `CONTINUE` outcomes from WMTS ETS 1.11. Maps and Coverages results came from development suites, not formal certification suites.
- Features Part 1 and Part 2 runs must distinguish official ETS 1.9 (`e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`), classpath or TEAM Engine runs, PR candidates, and unofficial local revisions. Local passes do not cancel official failures. `1.9-local-crs3d-integrated-r6` is not an official release.
- Features Part 3 (CQL2) is a bounded parsing and discovery profile. Features ETS 1.9 results do not validate Part 3.

## Check service discovery

Set `WMSURL`, `WMTSURL`, and `RESTBaseURL` to addresses the runner can reach. For a local service on port 18080, fetch and check both capabilities documents.

```bash
curl --fail \
  'http://127.0.0.1:18080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetCapabilities' \
  -o /tmp/ogc-wms-capabilities.xml

curl --fail \
  'http://127.0.0.1:18080/wmts?SERVICE=WMTS&REQUEST=GetCapabilities' \
  -o /tmp/ogc-wmts-capabilities.xml

xmllint --nonet --noout /tmp/ogc-wms-capabilities.xml
xmllint --nonet --noout /tmp/ogc-wmts-capabilities.xml
```

Verify layer names, formats, dimensions, supported coordinate systems, grid identifiers, and REST templates against the advertised operations. Fetch one tile and one map before starting a suite. Run `./scripts/check.sh --consumers` to check repository fixtures first.

## Prepare and start the test host

The [CITE example](../examples/cite/) requires external fixtures. Review [third-party notices](../THIRD_PARTY_NOTICES.md) before redistributing any fixture.

1. Check out [ets-wms13](https://github.com/opengeospatial/ets-wms13) at `9a45b91e8e1dc600f574002ac89342b20bac3106`. Extract the PNG and PGW files from `src/site/resources/png-worldfiles-wms-1.3.0.zip` into `data/`.
2. Convert the Blue Lake shapefiles (`BasicPolygons`, `Buildings`, `Forests`, `Lakes`, `NamedPlaces`, and `Ponds`) with GDAL from the repository root while `ets-wms13/` is checked out beside it.
3. Copy `src/main/resources/nodataSquare.png` from [ets-wmts10](https://github.com/opengeospatial/ets-wmts10) at `b259ee6eb551b171597a33d901cf6d45d156931e` into `data/`, preserving filename case.

```bash
ogr2ogr -f GeoJSON data/Lakes.json \
  ets-wms13/src/main/resources/data/shapefile/Lakes.shp -t_srs OGC:CRS84
```

Start the host bound to all interfaces inside an isolated test network. Replace `OGC_PUBLIC_URL` if your container runner uses a different gateway hostname.

```bash
OGC_CITE_DATA="$PWD/data" \
OGC_ADDR=0.0.0.0:18088 \
OGC_PUBLIC_URL=http://host.docker.internal:18088 \
go run ./examples/cite
```

| Route | Test data or operation |
| --- | --- |
| `/wms`, `/wms11` | WMS 1.3.0 and 1.1.1 |
| `/wmts`, `/wmts/1.0.0/WMTSCapabilities.xml` | WMTS KVP and REST discovery |
| `/tiles/`, `/info/`, `/samples/`, `/sampleinfo/` | REST tiles, sample layers, and feature information |
| `/tilesapi/` | Seven synthetic points across the equator, poles, and antimeridian, plus `WebMercatorQuad` tiles |
| `/processapi/` | Echo process with JSON `message` and plain text `copy` outputs, bounded in-memory jobs (0 to 5 s pause), and host-local `/processapi/input` references |

Use `basic=basic&queryable=queryable` for WMS 1.3.0 and `profile=queryable` for the WMS 1.1.1 wrapper. For WMTS, verify layer `TransparentNodata`, style `Default_style`, matrix `0`, row 0, and column 0. Maps and Coverages use the combined example at `/ogc`; pass a positive `noofcollections` limit (such as `100000`) because parts of the Maps development suite do not treat `-1` as unlimited.

## Run full WMTS REST and feature info tests

The ETS 1.11 automatic form (`wmts-auto.xml`) disables REST and `GetFeatureInfo`. Use the TEAM Engine 6.0.0-RC2 console and supply both XML forms for your deployment.

```bash
TE_BASE=/root/te_base sh test.sh \
  -source=/root/te_base/scripts/wmts/1.0.0/ctl \
  -suite=wmts:server.suite.base \
  -form=/root/wmts-full-form.xml \
  -form=/root/wmts-full-all-tests-form.xml
```

In the first `<values>` form, set `capabilities-url` and turn on `fail-early`, `include-CommonOperations-tests`, `include-GetCapabilities-tests`, `include-GetTile-tests`, `include-GetFeatureInfo-tests`, `include-kvp-get-encoding`, and `include-restful-encoding`. In the second form, set each `whichServer...tests` or `Tests` selector from `wmtsFunctions.xml` to `all`.

Run `viewlog.sh -session=<session> -html` to generate EARL and HTML reports, and keep the raw split logs. Because exporters can omit `CONTINUE` outcomes, treat the raw logs as authoritative. Track direct failures, inherited failures, skips, and inconclusive outcomes separately. See [October 15 test results](cite-results-2026-10-15.md).

## Compare Features Part 1 and Part 2 runs

Use the [Features Part 2 commands](features-crs.md#verify-coordinate-handling) for the official 1.9 JAR (`e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`). Keep classpath and all-in-one results separate. `test/citefeatures` serves 2D collections at the root API and 3D height data at `/three-dimensional/`; report both without deleting data. `test/citefeatures/run_ets.py` accepts only the pinned official 1.9 all-in-one JAR.

Replaying the historical comparison uses a separate ETS repository (`1.9-local-crs3d-integrated-r6`, ETS commit `721215892cc587c87b32c58e69f2f7b735d5af29`, product commit `2ca754a0d0f66160a0d080b9c557237f2de593be`), a matching `integration-lock.json`, both JARs, and an empty output directory. Run from the product repository root.

```sh
GO_BINARY=/path/to/go/bin/go python3 "$LOCAL_ETS_ROOT/local-verification/run_all.py" \
  --product-root "$PWD" --lock "$INTEGRATION_LOCK" \
  --local-jar "$LOCAL_ETS_JAR" --official-jar "$OFFICIAL_ETS_JAR" \
  --output "$NEW_RESULT_DIRECTORY"
```

The runner checks HEAD, dirty state, and artifact hashes before building the fixture from the frozen product commit and starting both suites on an ephemeral loopback port. Pass `--validate-only` to check provenance only. Any official failure makes the wrapper exit nonzero even when the local revision passes. See [the release record](release-v0.1.0-rc.1.md#features-suite-comparison).

## Record results and isolate issues

| Field | What to record |
| --- | --- |
| Suite | Name, release or commit, and selected test options |
| Service | Source revision, reachable URLs, and host settings |
| Data | Dataset version, layers, styles, matrices, and dimensions |
| Run | Timestamp, session ID, and runner environment |
| Outcomes | Raw statuses, assertions, and reports for every test |

Route parsing, catalog, and XML issues to the core packages. Route image sizes, bounds, styles, and pixel content issues to the provider. Route networking and response writing issues to the host adapter.
