# v0.1.0-rc.1 technical preview

English · [简体中文](release-v0.1.0-rc.1.zh-CN.md) · [Documentation](README.md)

The November 2, 2026 preview publishes the MIT-licensed core module for evaluation. It targets Go 1.24.0 or later. The source workspace and framework examples require Go 1.25.0 or later.

## Install the preview

Run this command in an existing Go module.

```bash
GOWORK=off go get github.com/mapseekai/ogc-api@v0.1.0-rc.1
```

Import the [public subpackages](public-api.md). The tag resolves to [f2c0e00](https://github.com/mapseekai/ogc-api/commit/f2c0e00db6dd67eaa6aaf95c5c7c623d35c214bd). The original release record left installation and exact-commit CI verification open. A later isolated consumer check installed the tag and read a landing page. Changes in [the unreleased section](../CHANGELOG.md#unreleased) require newer source.

## Scope and migration

The preview includes WMS, WMTS, discovery, read-only Features, collection tiles, maps, draft coverage reads, and process execution with external jobs. It adds conditional result states, optional empty tiles, bounded filter parsing, feature offsets, and paged collection metadata. Existing Reader methods remain intact.

Rename any ordinary filter property called `offset`. The name now selects an optional paging extension. Keep CRS transformation and CQL2 evaluation in the Reader. Supply HTTP adapters, authorization, storage, rendering, and job recovery in your application. The preview excludes Features writes, WFS, WCS, and a stable framework adapter SDK.

## Features suite comparison

The following counts are passes, failures, and skips, in that order. These historical products predate the final candidate.

| Suite and product | 2D | 3D |
| --- | --- | --- |
| Official ETS 1.9, TEAM Engine 6.0.0-RC2 classpath, `cd013ff` on October 30 | 249 / 0 / 5 | 87 / 3 / 10 |
| Official 1.9 all-in-one JAR, `2ca754a` on October 31 | 248 / 1 / 5 | 85 / 5 / 10 |
| Local `1.9-local-crs3d-integrated-r6`, `2ca754a` on October 31 | 249 / 0 / 5 | 144 / 0 / 5 |

The local revision has no official standing. Its results leave the original failures open. These suites cover Parts 1 and 2. No official Part 3 pass was recorded.

The historical archive identifies the executable artifacts by SHA-256.

- Official JAR `cb8c61c156898f42e9a9a0fbf721b3ac0a2aae6345c0ca0b7ed45f31e14faac2`
- Local r6 JAR `133699785490e5d90a5b0e24ca29e46867b00667ab5c8b8f8b4a153b79015a0d`

The archive used `freeze-v4/integration-lock.json` and `freeze-v4/validation-final.json`. It reused the v3 all-in-one comparison. Reproduction requires the binaries and fixtures listed in the lock. See [CITE setup](cite.md).

## Outstanding evidence

The [October 15 results](cite-results-2026-10-15.md) include two direct WMTS failures. Maps and Coverages used development suites. The candidate did not rerun the full official suite. A final release still requires the [release checks](release-readiness-2026-10-15.md#requirements-for-a-final-release), exact-commit CI, and distribution review. The project has no OGC certification.
