# Release assessment, October 14, 2026

English · [简体中文](release-readiness-2026-10-14.zh-CN.md) · [Documentation](README.md)

> Historical assessment. The [Go module release policy](release-policy.md) applies from v0.1.0. See [known issues](../KNOWN_ISSUES.md) for unresolved results.

The local engineering checks passed. Protocol conformance and distribution work remained open. See the [October 15 assessment](release-readiness-2026-10-15.md) for the follow-up.

## Scope at the time

The review covered WMS, WMTS, resource discovery, read-only CRS84 features, regular collection tiles, map rendering, draft coverage reads, and processes with external jobs. The HTTP contract included net/http, Gin, and Fiber. The host supplied authorization, reprojection, and job storage. Part 2 CRS selection and CQL2 came later.

## Reproduction and results

A sandbox restriction prevented loopback listeners in the first run. The team repeated the TCP tests with loopback access. The Staticcheck build could not read the newer Go export format. The run pinned analysis to Go 1.27.0 and kept the selected toolchain for tests and builds.

| Test environment | Result |
| --- | --- |
| Go 1.27.2 on macOS ARM64 | 32 of 32 checks passed |
| Go 1.25.0 on macOS ARM64 | 32 of 32 checks passed |
| Root tests across 18 implementation packages | 83.8% statement coverage |

The archived logs were under `.artifacts/release-readiness-20261014/`. The results file included source and test hashes. Test event counts included subtests and fuzz seeds. Current tool versions are listed in [developer setup](dependency-baseline.md).

## Outstanding work

Run applicable official suites, verify licensing and redistribution rights, check CI on the intended commit, and record the tag and release scope. Local cross-builds cannot demonstrate production behavior on each target OS.
