# Handle conditional reads

English · [简体中文](conditional-responses.zh-CN.md) · [Documentation](README.md)

Forward `If-None-Match` and `Accept-Encoding` to the matching fields on `api.Input` or `server.Input`. Join repeated header values with commas. The engine passes `response.Conditions` to map and tile providers, including the WMS and WMTS bridges.

## Choose a result

| Payload state | Body | When to use it |
| --- | --- | --- |
| `response.Content` | Non-nil, even for zero bytes | Default. The engine can convert a matching response to 304. |
| `response.NotModified` | Nil, length zero | The provider has verified the condition and current representation. Return 304 without reading the content. |
| `response.NoContent` | Nil, length zero | An explicitly enabled operation has a valid empty result. Return 204. |

For a backend that already verified the caller and validator, return a payload like this one.

```go
payload := response.Payload{
	State: response.NotModified,
	Cache: response.Cache{ETag: `"content-style-version"`, CacheControl: "private"},
	Vary:  "Authorization, X-API-Key, Accept-Encoding",
}
```

`Validate` checks ordinary content. Use `ValidateResult` for conditional outcomes. A missing tile, provider error, invalid format, or zero-length file never implies 204.

Enable `server.Config.AllowNoContent` for WMS GetMap and WMTS GetTile only. For API tiles, set `tiles.Service.AllowNoContent` on the relevant tileset. API Maps accepts 304 without rendered geometry and rejects 204.

## Recheck access before delivery

Resolve catalog visibility and call the provider before comparing tags. GET and HEAD accept weak comparisons and the wildcard `*`. A backend that returns `NotModified` must receive an actual condition.

Use `BeforeResponse` to recheck permissions and resource versions before handing off a successful read, including 204 and 304. On failure, the engine discards the result and closes the body. To handle changes during delivery, retain a lease or check the version during reads. Never attach a new tag to stale bytes. Authorize writes before executing them. POST and DELETE bypass this read hook.

## Keep cache entries distinct

Paged metadata uses `Cache-Control: private, no-cache`. The validator includes scope, path, accepted parameters, and representation bytes. Equivalent process path spellings share a validator. Small static directories retain `MetadataCacheControl`.

Choose the encoding and ETag for the actual bytes. The library does not recompress vector tiles. Merge `Vary` values with middleware headers such as `Authorization`. A wildcard takes precedence.

For 204 and 304, omit the body, content length, and content type. Keep the selected encoding, ETag, last modification time, cache policy, and variation headers on 304. Call [Finish](adapter-guide.md#send-the-response) even when the engine already discarded the stream.

## Test a round trip

Start the [demo](../README.md#run-the-sample-service) and repeat a request with its current validator. Expect `304 Not Modified` and no body.

```sh
url=http://127.0.0.1:8080/ogc/collections/world
tag=$(curl -fsSI "$url" | awk 'tolower($1) == "etag:" {print $2}' | tr -d '\r')
curl -i -H "If-None-Match: $tag" "$url"
```

See [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) sections 13.1.2, 13.2.1, 15.3.5, and 15.4.5.
