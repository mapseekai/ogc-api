# Handle conditional reads

English · [简体中文](conditional-responses.zh-CN.md) · [Documentation](README.md)

Use this guide to wire `If-None-Match`, `Accept-Encoding`, 304 responses, and opt-in 204 responses into your server adapter and providers. This contract coordinates requests, response headers, and cleanup without supplying a cache, compressor, store, or authorization engine.

## Forward conditional headers

Pass `If-None-Match` and `Accept-Encoding` to the matching fields on `api.Input` or `server.Input`. Join repeated header values with commas. In Fiber adapters, copy borrowed header strings before retaining them. Legacy `server.Config.MaxHeaderBytes` defaults to 16 KiB and caps the combined length of `If-None-Match`, `Accept-Encoding`, and `Accept`. The resource API enforces its own header budget.

The engine populates `response.Conditions` on WMS map requests, WMTS tile requests, `tiles.Request`, and `maps.Request`. The `tiles.WMTS` and `maps.WMS` bridges preserve those values. They are header inputs, never KVP parameters, so query strings cannot override them. Existing `Reader` and `Renderer` signatures stay unchanged.

## Choose a payload state

| Payload state | Body and length | When to use it |
| --- | --- | --- |
| `response.Content` | Non-nil body, even for zero bytes | Default. Zero bytes still returns 200. A matching condition converts it to 304. |
| `response.NotModified` | Nil body, length 0 | The provider verified access, version, and `If-None-Match`. Returns 304 without reading content. |
| `response.NoContent` | Nil body, length 0 | An explicitly enabled operation has a valid empty result. Returns 204. |

If your backend already verified the caller and validator, return a `response.Payload` like this one.

```go
payload := response.Payload{
	State: response.NotModified,
	Cache: response.Cache{ETag: `"content-style-version"`, CacheControl: "private"},
	Vary:  "Authorization, X-API-Key, Accept-Encoding",
}
```

`Payload.Validate` checks ordinary content and rejects non-`Content` states. Use `Payload.ValidateResult` with an explicit policy for conditional outcomes. A missing tile, provider error, invalid format, or zero-length file never implies 204.

Enable `server.Config.AllowNoContent` for WMS `GetMap` and WMTS `GetTile` (KVP and REST) only. It is disabled by default and never applies to Capabilities or `FeatureInfo`. For API tiles, set `tiles.Service.AllowNoContent` on the target tileset. API Maps accepts 304 without rendering an image and rejects 204. This is a host compatibility policy rather than a claim that WMTS requires 204.

## Recheck access before delivery

1. Resolve catalog visibility, validate protocol and coordinate parameters, and call the provider before comparing validators.
2. Allow weak ETag comparisons and the wildcard `*` on GET and HEAD requests. Any backend returning `response.NotModified` must have received an actual `If-None-Match` condition.
3. Configure `server.Config.BeforeResponse` or `api.Config.BeforeResponse` to recheck permissions, shutdown state, and resource versions before delivering a successful read, including 204 and 304.
4. Return an error from `BeforeResponse` to discard the result and close its body.

`BeforeResponse` runs only on GET and HEAD reads. POST and DELETE requests bypass it so side effects cannot be reversed after execution. Authorize writes before executing them. Read identity and version info from the request context instead of shared mutable state. This hook is not a database transaction or delivery lock. To handle changes during transfer, hold a version or lease and check it inside your deferred reader. Never attach a new ETag to stale bytes.

## Keep cache entries distinct

OpenAPI documents optional `If-None-Match` on GET operations, optional `ETag` on 200 and 304 responses, and bodyless 304 responses.

For `/processes`, default paging returns 10 items per page (`limit` 1 to 1,000, non-negative `cursor`). When 1 to 10 processes are published without paging parameters, the route uses `MetadataCacheControl`. It serves the pre-encoded document by default. An explicit `f` is preserved in the `self` link and the ETag reflects the resulting document bytes. More processes or explicit paging parameters switch to `Cache-Control: private, no-cache`, with an ETag derived from scope, canonical path, query parameters, and bytes. `/%70rocesses` and `/processes` share the same validator within a scope. Empty `limit` or `cursor` values return 400. Without published processes, the route returns 404.

Choose the encoding and ETag for the exact bytes returned. The library does not decompress or recompress MVT or MLT tiles. `Payload.Vary` merges with protocol `Accept` and `Accept-Encoding` headers and adapter headers such as `Authorization` and `X-API-Key`, deduplicating case-insensitively with `*` taking precedence. `Vary` is not an authorization mechanism, so set `Cache-Control` appropriately for private data.

200 responses keep `Content-Type`, `Content-Encoding`, length, and cache metadata. 204 and 304 responses omit the body, `Content-Length`, and `Content-Type`. 304 keeps the selected `Content-Encoding`, `ETag`, `Last-Modified`, `Cache-Control`, and `Vary`. When ordinary content matches a condition, the engine closes the discarded stream without reading it. Call [Finish](adapter-guide.md#send-the-response) on every outcome, including 204, 304, HEAD, cancellation, and write failures. Repeated `Finish` calls are safe.

## Test a round trip

Start the [demo](../README.md#run-the-sample-service) and repeat a request with its current validator. Expect `304 Not Modified` with no body.

```sh
url=http://127.0.0.1:8080/ogc/collections/world
tag=$(curl -fsSI "$url" | awk 'tolower($1) == "etag:" {print $2}' | tr -d '\r')
curl -i -H "If-None-Match: $tag" "$url"
```

Conditional ordering, weak comparison, and bodyless semantics follow [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) sections 13.1.2, 13.2.1, 15.3.5, and 15.4.5.

## Next steps

- [Connect an HTTP server](adapter-guide.md) to forward headers and call `Plan.Finish` correctly.
- [Page through features and catalogs](pagination.md) to see how paged metadata handles private validators.
- [Size a deployment for concurrent requests](high-concurrency.md) for header budgets and active stream limits.
