# Run OGC conformance tests

English · [简体中文](cite.zh-CN.md) · [Documentation](README.md)

See the [release policy](release-policy.md) and [known issues](../KNOWN_ISSUES.md) before interpreting the historical results. Certification depends on the deployed service.

Use a dedicated deployment with fixed public URLs and test data. The [OGC CITE platform](https://cite.opengeospatial.org/) must be able to reach the service. Record the product commit, suite version, runtime, data revision, enabled classes, and raw reports for every run.

## Check service discovery

Set `WMSURL`, `WMTSURL`, and `RESTBaseURL` to addresses the runner can reach. For a local service on port 18080, fetch the two capabilities documents.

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

Check layer names, formats, dimensions, supported systems, grid identifiers, and templates against the advertised operations. Request a tile and a map before running the suite.

## Prepare the test host

The [CITE example](../examples/cite/) needs external fixtures. Check the [third-party notices](../THIRD_PARTY_NOTICES.md) before redistributing any of them.

1. Check out [ets-wms13](https://github.com/opengeospatial/ets-wms13) at `9a45b91e8e1dc600f574002ac89342b20bac3106`. Extract the PNG and PGW files from `src/site/resources/png-worldfiles-wms-1.3.0.zip` into `data/`.
2. Convert the Blue Lake shapefile with GDAL. Run the command from the project root with the suite checkout in `ets-wms13/`.
3. Copy `src/main/resources/nodataSquare.png` from [ets-wmts10](https://github.com/opengeospatial/ets-wmts10) at `b259ee6eb551b171597a33d901cf6d45d156931e` into `data/`. Preserve filename case.

```bash
ogr2ogr -f GeoJSON data/Lakes.json \
  ets-wms13/src/main/resources/data/shapefile/Lakes.shp -t_srs OGC:CRS84
```

The following example binds all interfaces for a containerized runner. Use an isolated test network. Replace the public hostname if your container uses a different gateway.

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
| `/tiles/`, `/info/` | REST tiles and feature information |
| `/tilesapi` | Seven synthetic points and collection tiles |
| `/processapi` | Echo process with JSON and plain text outputs |

Use `basic=basic&queryable=queryable` for WMS 1.3.0 and `profile=queryable` for the WMS 1.1.1 wrapper. Check the WMTS `TransparentNodata` layer, `Default_style`, matrix `0`, row 0, and column 0.

## Exercise WMTS REST and feature info

The ETS 1.11 automatic form disables REST and GetFeatureInfo. Use the TEAM Engine 6.0.0-RC2 console and prepare both XML forms for your deployment. The command assumes the runner paths shown below.

```bash
TE_BASE=/root/te_base sh test.sh \
  -source=/root/te_base/scripts/wmts/1.0.0/ctl \
  -suite=wmts:server.suite.base \
  -form=/root/wmts-full-form.xml \
  -form=/root/wmts-full-all-tests-form.xml
```

Keep the split logs. The exporter can omit CONTINUE outcomes. Track direct failures, inherited failures, skips, and inconclusive results separately. See [October test results](cite-results-2026-10-15.md).

## Compare Features runs

Use [the Features Part 2 commands](features-crs.md#verify-coordinate-handling) for the official 1.9 JAR. Its tag points to `e7c8a96deff936f7ae9c4cbbafb900ce65371d2c`. Keep classpath and all-in-one results separate.

Replaying the historical local comparison requires a separate suite checkout, a matching integration lock, both JARs, and an empty output location. Set the paths in the command to the actual artifacts.

```sh
GO_BINARY=/path/to/go/bin/go python3 "$LOCAL_ETS_ROOT/local-verification/run_all.py" \
  --product-root "$PWD" --lock "$INTEGRATION_LOCK" \
  --local-jar "$LOCAL_ETS_JAR" --official-jar "$OFFICIAL_ETS_JAR" \
  --output "$NEW_RESULT_DIRECTORY"
```

The external runner verifies the source revision, working tree, and artifact hashes. Preserve failures from the original suite even if the local revision passes. These runs cover Parts 1 and 2 only. See [the release record](release-v0.1.0-rc.1.md#features-suite-comparison).
