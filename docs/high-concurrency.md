# Size a deployment for concurrent requests

English · [简体中文](high-concurrency.zh-CN.md) · [Documentation](README.md)

Set `MaxConcurrent` on `api.Config` or `server.Config`. The zero value selects 1,024 active responses. Admission covers catalog lookup, provider work, and transfer to the client. A slow download holds a slot until `Finish`. When all slots are occupied, new requests receive 503.

Choose a limit that fits the connection pool and the memory cost of active streams. Configure server deadlines, connection limits, and request header limits separately.

## Resource API defaults

| Resource | Limit |
| --- | ---: |
| Raw query | 64 KiB |
| Escaped path | 16 KiB |
| Query parameters | 128 |
| Protocol request headers | 16 KiB |
| Process execution body | 1 MiB |
| Encoded feature | 1 MiB |
| JSON result document | 8 MiB |
| Static discovery documents per snapshot | 64 MiB |

[WMS and WMTS limits](compatibility.md#default-wms-and-wmts-limits) differ. Allow additional memory for images, database cursors, HTTP buffers, and old snapshots. Encoding budgets include escaped strings, links, and base64 expansion. Raw JSON whitespace counts toward input size.

## Keep streams cancellable

Use the supplied context for provider I/O and iterator reads. A zero engine timeout inherits the caller's deadline. A timeout cannot interrupt a driver that ignores cancellation. Close upstream resources on early return.

The API observer receives `reject` for refused requests and `start`, `business`, `handoff`, and `finish` for accepted work. Observer callbacks run synchronously. Keep them short and concurrency-safe. Record protocol failures separately from transfer errors.

## Replace providers under load

Use `api.AtomicCatalog` for a resource snapshot. For both engines, see the publication code in [the combined server](../examples/ogcapi/). Wait for the old generation's drain channel before closing its exclusive providers. Shared providers need a separate owner. With deferred Fiber streams, handler return can precede completion. Track `Finish` instead.

## Measure the right workload

```bash
go test -race -count=5 -run 'TestTwoThousand|TestAtomic|TestInFlight|TestScoped|TestObserver' ./api
go test -race -count=5 -run 'TestAdmission|TestClosePanic' ./server
go test -count=1 -run '^TestPooledHTTPConcurrency$' -v ./examples/ogcapi
go test -run '^$' -bench 'Benchmark(MetadataParallel|TileParallel|CollectionStream)$' \
  -benchmem -cpu=1,4,8 -count=3 -benchtime=300ms ./api ./features
```

The admission test holds 2,000 responses. With 64 slots, only 64 can proceed until a response finishes. The HTTP test uses 64 clients to send 2,000 requests for a fixed in-memory tile. Parallel benchmark time divides wall time by operations. Measure tail latency separately with your real data store.

See [the upgrade report](upgrade-test-report.md) for historical measurements.
