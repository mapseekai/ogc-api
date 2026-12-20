# Size a deployment for concurrent requests

English · [简体中文](high-concurrency.zh-CN.md) · [Documentation](README.md)

Use this guide to configure concurrency admission, memory budgets, cancellation, and live snapshot replacement for `api.Engine` and `server.Engine`. Choose a limit that fits your database connection pool and the memory cost of active streams.

## Configure admission limits

Set `MaxConcurrent` on `api.Config` or `server.Config`. A zero value selects 1,024 active responses. Admission uses an atomic counter with no wait queue and spawns no goroutines for waiters. When all slots are occupied, new requests immediately receive 503 with `Retry-After: 1`.

Each slot covers catalog lookup, provider execution, and response delivery until `Plan.Finish`. A slow download keeps holding its slot after the handler returns. `MaxConcurrent` does not cap QPS, accepted TCP connections, or request-body reads, so configure server deadlines, connection limits, header limits, rate limits, and authentication separately.

## Check default resource limits

| Resource | Default limit | Enforcement point |
| --- | ---: | --- |
| Raw query | 64 KiB | Before allocating the parameter map |
| Escaped path | 16 KiB | Before routing |
| Query parameters | 128 | Before decoding |
| Protocol request headers | 16 KiB | Before parameter and catalog handling |
| Process execution JSON body | 1 MiB | When reading and parsing execution input |
| Encoded feature | 1 MiB | During single-feature encoding |
| JSON result document | 8 MiB | During bounded result assembly |
| Pre-encoded discovery documents per snapshot | 64 MiB | During snapshot construction |

[WMS and WMTS limits](compatibility.md#default-wms-and-wmts-limits) differ. These budgets bound individual requests, features, and snapshots rather than total process RSS or Go heap peaks. Encoding budgets account for feature IDs, links, JSON escaping, and base64 expansion before primary allocations. Whitespace in raw JSON counts toward input size. Reserve extra memory for rendered images, database cursors, HTTP buffers, and draining snapshots.

## Keep streams cancellable

Features streaming pulls one feature at a time via `Iterator.Next(ctx)` and checks both the requested `Limit` and emitted count. A mid-stream error stops transfer instead of completing a truncated document. Tiles, coverages, maps, and single raw process outputs use `response.Payload`. Multi-output process responses concatenate readers with `io.MultiReader` instead of `io.Pipe` or background goroutines.

Use the request context for provider I/O and iterator reads. A zero engine timeout inherits the caller deadline. Engine timeouts cover catalog reads, provider calls, and normal response reads, and the context cancels after `Plan.Finish` rather than when `Handle` returns. A timeout cannot stop a driver that ignores cancellation, so close upstream resources on early return.

Report delivery failures to `Finish`. `BytesRead` counts bytes read into the transport layer, not bytes acknowledged by the client. Do not re-enter `Plan.Finish` from inside its completion callback. Rewriting `OnFinish`, panicking in callbacks, or panicking during `Close` does not skip internal cancellation or slot release.

The API observer receives `reject` for refused requests and `start`, `business`, `handoff`, and `finish` for accepted work. Observer callbacks run synchronously. Keep them short, nonblocking, and concurrency-safe. Record protocol failures separately from transfer errors.

## Replace providers under load

`api.NewSnapshot` copies metadata, validates the catalog, indexes tile matrices, encodes discovery documents, and computes ETags at publication time. Read requests grab one immutable snapshot pointer without copying the catalog or scanning all layers.

Use `api.AtomicCatalog` to swap a resource API snapshot atomically. For both engines together, follow the `publication` pattern in [the combined server](../examples/ogcapi/). Wait for the old generation's drain channel to close before closing its exclusive providers. Shared providers need a separate owner. With deferred Fiber streams, handler return can precede transfer completion, so track `Plan.Finish` instead.

## Measure the right workload

The repository separates three kinds of evidence:

1. **Admission stress tests.** 2,000 callers hold active responses simultaneously. All 2,000 pass with a limit of 2,048, while a limit of 64 admits 64 and rejects the rest until completion.
2. **Local TCP contract tests.** 64 pooled HTTP/1.1 clients send 2,000 requests for a fixed in-memory tile to verify status codes, payloads, reads, and cleanup.
3. **Microbenchmarks.** Parallel metadata, tile request, and 100-feature stream benchmarks report wall time, `B/op`, and `allocs/op`.

```bash
go test -race -count=5 -run 'TestTwoThousand|TestAtomic|TestInFlight|TestScoped|TestObserver' ./api
go test -race -count=5 -run 'TestAdmission|TestClosePanic' ./server
go test -count=1 -run '^TestPooledHTTPConcurrency$' -v ./examples/ogcapi
go test -run '^$' -bench 'Benchmark(MetadataParallel|TileParallel|CollectionStream)$' \
  -benchmem -cpu=1,4,8 -count=3 -benchtime=300ms ./api ./features
```

`RunParallel` reports total wall time divided by operations, not per-request P95. Measure tail latency separately against your real data store. See [the upgrade report](upgrade-test-report.md) for historical measurements.

## Next steps

- [Connect an HTTP server](adapter-guide.md) to integrate `Plan.Finish`, timeouts, and Fiber streaming.
- [Handle conditional reads](conditional-responses.md) to cut redundant body reads with 304 and 204 responses.
- [Protocol support](compatibility.md#default-wms-and-wmts-limits) to review WMS and WMTS default limits.
