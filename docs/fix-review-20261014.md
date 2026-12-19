# Implementation review, October 14, 2026

English · [简体中文](fix-review-20261014.zh-CN.md) · [Documentation](README.md)

The team reviewed a working tree based on `3fc08c9015dade0e6f143763802efc5c37f53ddc`. The [machine report](fix-review-results.json) records the source fingerprint, test commands, and five review passes.

## Corrections

| ID | Behavior after the change |
| --- | --- |
| R1 | Check escaped strings, links, and base64 expansion before allocating large JSON outputs. |
| R2 | Attempt every output close, combine ordinary errors, and propagate the first panic after cleanup. |
| R3 | Preserve the job and process IDs and require dismissed state after dismissal. |
| R4 | Match the wildcard on a selected representation even when no ETag exists. |
| R5 | Validate the original ID before copying metadata. Use `common.ValidID` for routing too. |
| R6 | Distinguish absent, null, invalid types, and unknown enum values in process options. |
| R7 | Describe arbitrary JSON, binary, multipart, and reference results in OpenAPI. |
| R8 | Use the same combined router in the example and tests, including WMTS REST. |

Snapshot construction now separates matrix, collection, process, and discovery preparation. The two engines default to 1,024 admitted responses. The example waits for outstanding requests before retiring a generation.

## Validation

The review covered dependencies, allocation and cleanup, cancellation and publication, wire behavior, and final code checks. The final pass included Fiber panic diagnostics. Ten fuzz targets ran for ten seconds each. The team repeated admission tests with 2,000 callers and tested provider replacement during reads.

All 32 groups passed. The root logged 339 passing events, Fiber 63, and Gin 61. The 463 events include subtests and fuzz seeds. Cross-package coverage reached 3,253 of 3,874 statements, or 84.0%. The isolated Go 1.24.0 core passed. Pure Go cross-builds targeted Linux amd64 and Windows amd64. The team also checked XML fixtures and independent consumers.

## Allocation results

| Workload | Before | After |
| --- | ---: | ---: |
| Reject a 4 MiB ID with a 1 KiB limit | 8,408,538 B/op | 0 B/op |
| Reject a 4 MiB link with a 1 KiB limit | 4,203,760 B/op | 0 B/op |
| Stream 100 features | 56,677 B/op | 44,145 B/op |
| Allocations for 100 features | 1,107 | 709 |

The rejection measurements count additional allocations after the input already exists. See [the release assessment](release-readiness-2026-10-14.md) for remaining checks.
