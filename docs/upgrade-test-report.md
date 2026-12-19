# Resource API upgrade tests, October 14, 2026

English · [简体中文](upgrade-test-report.zh-CN.md) · [Documentation](README.md)

The upgrade added resource APIs alongside WMS and WMTS. The team used Go 1.27.0 on an Apple M4 running macOS ARM64. The baseline passed 26 groups. The expanded run passed 31.

## Results

| Measurement | Recorded value |
| --- | --- |
| Passing test events, including subtests | 268 core, 37 Fiber, 36 Gin |
| Public declarations with GoDoc | 254 |
| Coverage | 2,984 of 3,607 statements, 82.73% |
| Focused race tests | 10 repetitions per group, 120 passing events |
| Fuzz targets | 9, including Common, Maps, Coverages, Features, and Processes |
| External core dependencies | None |

The tests exercised resource discovery, feature streams, tile grids, maps, coverage reads, raw and document outputs, multipart transfers, and external jobs. Shared HTTP tests covered negotiation, HEAD, 304, cancellation, and cleanup.

## Single-CPU microbenchmarks

| Operation | ns/op before and after | Bytes before and after | Allocations before and after |
| --- | --- | --- | --- |
| Metadata | 743.7 to 545.8 | 1,163 to 955 | 20 to 15 |
| Tile | 1,272 to 1,013 | 1,520 to 1,184 | 24 to 19 |

These measurements used local fixtures. Production rendering, database access, and network delays require their own tests. See [machine results](upgrade-test-results.json) and [load test commands](high-concurrency.md#measure-the-right-workload).
