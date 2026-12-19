# Regression record, October 13, 2026

English · [简体中文](go-review-fixes.zh-CN.md) · [Documentation](README.md)

The [Go review](go-review.md) closed eight findings. Historical log positions refer to the source layout at the time.

| ID | Change | Regression check |
| --- | --- | --- |
| R1 | Allow one second to read error XML under the parent context after a business timeout | `TestTimeoutExceptionRemainsReadable`, `TestErrorResponseHonorsParentCancellation` |
| R2 | Close owned content and cancel the context on observer panic, then propagate the panic | `TestObserverPanicReleasesTransferredBody`, `TestFinishObserverPanicStillCancelsAndCloses` |
| R3 | Check fixed REST templates against the full grid and layer limits | `TestFixedResourcesUseCatalogMatrixLimits` |
| R4 | Share reserved dimension names between catalog and router | `TestDimensionReservedNamesAgreeAcrossCatalogAndREST` |
| R5 | Check list lengths before expansion while preserving escaped commas and empty entries | `TestListLimitPreservesWireSemantics` |
| R6 | Allocate the field map only after matching the complete path | `TestRESTCandidateCountDoesNotIncreaseAllocations` |
| R7 | Document defaults, mutation, concurrency, and ownership | `scripts/check_go.go` |
| R8 | Include formatting and static analysis across modules | `scripts/format.py` and Staticcheck |

## Recorded benchmarks

| Operation | ns/op | B/op | Allocations |
| --- | ---: | ---: | ---: |
| REST, one template | 1,445 | 3,211 | 36 |
| REST, 16 templates | 1,506 | 3,212 | 36 |
| REST, last of 256 templates | 2,712 | 3,212 | 36 |
| WMS, one layer | 1,745 | 2,520 | 38 |
| Reject 65 layers | 1,664 | 2,584 | 35 |
| Reject 30,000 layers | 72,028 | 67,864 | 35 |
| Fixed GetTile request | 1,959 | 3,063 | 45 |

```bash
go test -run '^$' -bench '^Benchmark(EngineGetTile|RESTRouteScale|LayerLimitAllocations)$' \
  -benchmem -benchtime=300ms -count=3 ./server ./wmts ./wms ./wmts ./wms
```

Checking more REST templates increased matching time while allocation counts stayed flat. The large rejected list still incurred the cost of reading the longer request. See [the raw report](go-review-results.json).
