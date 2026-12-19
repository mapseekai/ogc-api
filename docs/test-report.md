# Local test record, October 13, 2026

English · [简体中文](test-report.zh-CN.md) · [Documentation](README.md)

All 26 groups passed on macOS 15.6.1, ARM64, with Go 1.27.0. The [machine report](test-results.json) records the commands and source fingerprint. The run lasted from 02:40:37 to 02:41:21 UTC.

## Module results

| Module | Passing test events | Staticcheck, vet, race, and CGO-disabled build |
| --- | ---: | --- |
| Root | 137 | Passed |
| Fiber | 37 | Passed |
| Gin | 36 | Passed |

The checks covered 128 exported declarations, WMS and WMTS parsing, catalog validation, streaming, cancellation, real TCP adapters, and independent consumers. The XML checks covered 14 fixtures. The applicable DTD or schema determined which fixtures received validation beyond well-formedness. See [the schema lock](schemas.lock.json).

## Fuzz runs

| Target | Executions | Result |
| --- | ---: | --- |
| KVP | 12,704 | Passed |
| WMS | 15,201 | Passed |
| WMTS KVP | 64,824 | Passed |
| WMTS REST | 26,142 | Passed |

Use these commands to exercise the corresponding paths in the current checkout.

```bash
./scripts/check.sh --consumers

go test -race -count=5 \
  -run 'TestTimeout|TestObserver|TestBusinessTimeout|TestError|TestFinish|TestFixed|TestDimensionReserved|TestRESTCandidate' \
  ./server ./wmts ./examples/internal/nethttp

go test -run '^$' -bench '^Benchmark(EngineGetTile|RESTRouteScale|LayerLimitAllocations)$' \
  -benchmem -benchtime=300ms -count=3 ./server ./wmts ./wms
```

Use [developer setup](dependency-baseline.md) for current tool versions. Local checks do not establish OGC conformance.
