# OGC suite results, October 15, 2026

English · [简体中文](cite-results-2026-10-15.zh-CN.md) · [Documentation](README.md)

The team tested a working tree based on `8a8ff6146747b928a93accab61d1c2c3c250f6ee` on macOS ARM64 with Linux amd64 images, Maven, and Java 17. Two direct WMTS failures remained. These results predate the preview release.

## Recorded outcomes

| Suite | Passed | Direct failures | Skipped | Scope |
| --- | ---: | ---: | ---: | --- |
| Features 1.9 | 100 | 0 | 25 | Core and GeoJSON. Part 2 undeclared |
| Tiles 1.2 | 15 | 0 | 1 | Collection tiles only |
| WMS 1.3.0, ETS 1.34 | 163 | 0 | 0 | Required Basic and Queryable groups |
| WMS 1.1.1, ETS 1.23 | 99 | 0 | 0 | General, Basic, Queryable, strict bbox |
| Processes 1.3 | 50 | 0 | 4 | Sync, async, jobs, JSON and text, invalid input |
| WMTS 1.11 | 91 | 2 | 13 | Three additional inherited failures and nine CONTINUE outcomes |
| Maps 1.10-SNAPSHOT | 15 | 0 | 9 | Development tests for dataset and collection maps |
| Coverages 0.1-SNAPSHOT | 5 | 0 | 0 | Draft metadata tests and separate CIS schema validation |

TestNG counts come from the reports. CTL includes summary nodes. The counts cannot be read as independent requirements. Earlier WMS runs recorded five failures on recommended metadata. The required groups above do not settle those findings.

## Remaining WMTS failures

For an out-of-range I or J pixel, the implementation returned HTTP 400, the correct locator, and `PointIJOutOfRange`. The KVP suite expected a different exception code. [Upstream issue 99](https://github.com/opengeospatial/ets-wmts10/issues/99) records the discrepancy. The corresponding REST tests passed.

Optional themes, legends, formats, and negative cases that could not be constructed from fixed templates account for some skips. The exporter omitted some CONTINUE results. Retain the raw split logs.

## What changed during testing

- The WMTS parser accepted lowercase `all` alongside `All` for the Sections parameter.
- The process fixture produced distinct JSON and text outputs. Invalid formatted input exposed a problem-response negotiation error. The final run exercised that case.
- Map links shared a negotiable URL to avoid double encoding of media types. The renderer returned PNG, JPEG, and TIFF. Default CRS84 maps omitted the optional `Content-Crs` header.
- Dataset maps advertised extent, CRS, and collection choices. Coverages published paired CIS domain and range metadata. These changes resolved 14 earlier failures in the development definitions.

The Maps and Coverages suites were development snapshots. Visual checks and production GIS workloads remain separate. The runs did not certify a deployment.

## Evidence

The original run stored results in `.artifacts/cite-20261015-maps/results.json` and `.artifacts/cite-20261015-all/results.json`. Earlier batches used `.artifacts/cite-20261014/` and `.artifacts/cite-20261015/`. These are local archive paths. See [runner setup](cite.md) and [later Features tests](release-v0.1.0-rc.1.md#features-suite-comparison).
