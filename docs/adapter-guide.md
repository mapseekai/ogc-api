# Connect an HTTP server

English · [简体中文](adapter-guide.zh-CN.md) · [Documentation](README.md)

Use an HTTP adapter to forward raw requests to `server.Engine` or `api.Engine`, stream the returned `response.Plan`, and call `Finish`. You need an initialized engine and a server such as `net/http`, Gin, or Fiber v3.

| Server | Entry point | Handler |
| --- | --- | --- |
| Standard library | [net/http](../examples/nethttp/main.go) | [Handler and APIHandler](../examples/internal/nethttp/handler.go) |
| Gin | [Gin](../examples/gin/main.go) | `gin.WrapH` around the standard handler |
| Fiber v3 | [Fiber](../examples/fiber3/main.go) | [Private handler](../examples/fiber3/handler.go) |

The shared `net/http` helper lives in `examples/internal/`. Fiber keeps private functions `ogcHandler`, `apiHandler`, and `sendPlan` inside its example module. Implement the equivalent logic in your own module. See [the combined router](../examples/ogcapi/main.go) to serve both API families together.

## Bind the routes

The standard library example selects the protocol at the route boundary.

```go
mux.Handle("/wms", nethttp.Handler(engine, server.Endpoint{
	Protocol: owscore.WMS,
}))

mux.Handle("/wmts", nethttp.Handler(engine, server.Endpoint{
	Protocol: owscore.WMTS,
}))

mux.Handle("/tiles/", nethttp.Handler(engine, server.Endpoint{
	Protocol: owscore.WMTS,
	Binding:  owscore.REST,
}))
```

Set `server.Config.AllowHEAD` to accept HEAD on WMS and WMTS endpoints. For a shared `/ows` endpoint, pass `server.Endpoint{}` so the `SERVICE` parameter selects the protocol. Set `Scope` from a trusted route or authenticated identity.

## Forward requests to the engine

Populate these fields before calling `Handle`:

| Field | Value |
| --- | --- |
| `Input.Method` | Raw HTTP method |
| `Input.RawQuery` | Original query string preserving empty values, duplicates, and escapes |
| `Input.EscapedPath` | Original escaped request path |
| `Input.Protocol` and `Binding` | Protocol and binding chosen by the host route (for `server.Engine`) |
| `Input.Scope` | Trusted authorization scope |
| `Context` | Request context whose lifetime covers callbacks and body reading |

Follow these steps for each request:

1. Pass the request context, method, `r.URL.RawQuery`, and `r.URL.EscapedPath()`. Rebuilding a query string can drop duplicate keys and escaped commas.
2. Copy strings borrowed from pooled framework buffers so they remain valid until `Plan.Finish`. Leave literal plus signs in paths intact and let the engine decode each segment once.
3. Join all field lines of `Accept`, `If-None-Match`, `Accept-Encoding`, and `Prefer` in arrival order with `, `. A second `Accept: application/json;q=0` excludes JSON even after `Accept: */*`. Keep quoted commas intact. The engine skips empty `Accept` list elements within its 8192-byte limit, while a list containing only commas and spaces returns 406. For process execution, also pass the body and `Content-Type`.

```go
accept := strings.Join(r.Header.Values("Accept"), ", ")
prefer := strings.Join(r.Header.Values("Prefer"), ", ")
```

4. Call `Handle`. Handle Go errors before committing response headers. When `Handle` returns a plan, write its `Status` even if `ProtocolError` holds a diagnostic.

## Send the response

The following package adapts `api.Engine` to `net/http`. Register `APIHandler(engine, "public")` at `/ogc/` for a public snapshot with that prefix. For protected collections, derive the scope from authenticated middleware on every request.

```go
package integration

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/response"
)

// APIHandler connects a resource-oriented engine to net/http. Use a trusted scope.
func APIHandler(engine *api.Engine, scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plan, err := engine.Handle(r.Context(), api.Input{
			Method: r.Method, EscapedPath: r.URL.EscapedPath(), RawQuery: r.URL.RawQuery,
			Accept: strings.Join(r.Header.Values("Accept"), ", "), IfNoneMatch: strings.Join(r.Header.Values("If-None-Match"), ", "),
			AcceptEncoding: strings.Join(r.Header.Values("Accept-Encoding"), ", "),
			ContentType:    r.Header.Get("Content-Type"), Prefer: strings.Join(r.Header.Values("Prefer"), ", "),
			Body: r.Body, Scope: scope,
		})
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		writePlan(w, r, plan)
	}
}

func writePlan(w http.ResponseWriter, r *http.Request, plan *response.Plan) {
	body := &countingReader{Reader: plan.Body}
	defer func() {
		// Finish is idempotent; this fallback also cleans up a panicking Reader.
		_ = plan.Finish(body.n, errors.New("transport interrupted before completion"))
	}()
	for key, value := range plan.Headers {
		if strings.EqualFold(key, "Vary") {
			value = response.MergeVary(append(w.Header().Values("Vary"), value)...)
		}
		w.Header().Set(key, value)
	}
	w.WriteHeader(plan.Status)
	if r.Method == http.MethodHead || plan.Status == http.StatusNoContent || plan.Status == http.StatusNotModified {
		_ = plan.Finish(0, nil) // Cleanup errors are delivered to the observer.
		return
	}
	_, sendErr := io.Copy(w, body)
	if err := plan.Finish(body.n, sendErr); err != nil {
		// Headers are committed: abort the transfer instead of appending XML.
		panic(http.ErrAbortHandler)
	}
}

// io.Copy reports bytes written. A failed write can consume only part of a read.
type countingReader struct {
	io.Reader
	n int64
}

func (r *countingReader) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	r.n += int64(n)
	return n, err
}
```

Report the bytes read from the response body, including bytes consumed before a short write or panic. The return value of `io.Copy` counts bytes written.

When `AllowHEAD` is enabled, HEAD returns the response headers and closes the body without sending content. If a stream fails after headers go out, abort the transfer with `http.ErrAbortHandler` instead of writing a second error document. See [writePlan](../examples/internal/nethttp/handler.go) for the full failure path.

## Adapt the lifecycle to Fiber

Fiber can read response bodies after the handler returns. The [Fiber example](../examples/fiber3/handler.go) passes an `asyncBody` wrapper to `SendStream`, counts bytes read, and calls `Plan.Finish` inside fasthttp's `CloseWithError`.

Keep the body and request context alive until transmission finishes. If setup fails before handing the stream to Fiber, call `Plan.Finish` in the handler. After upgrading Fiber or fasthttp, run the [deferred-read tests](../examples/fiber3/handler_test.go) alongside the shared TCP contract tests.

## Configure host middleware

Configure authentication, CORS, rate limiting, tracing, recovery middleware, and read, write, and idle connection deadlines in your host server. Coordinate compression middleware with the payload's `ContentEncoding`. Pass trusted public addresses to `WMSURL`, `WMTSURL`, and `RESTBaseURL`.

Observer finish events record server-side transfer outcomes and `BytesRead`.

## Test your adapter

Start a loopback TCP listener and register cleanup with `t.Cleanup`.

- Call `adaptertest.Run(t, factory)` for WMS and WMTS. It tests versions, routing, metadata, pixel queries, content lengths, HEAD, timeouts, client disconnects, and resource cleanup.
- Call `adaptertest.RunAPI(t, factory)` for resource APIs. It tests discovery, features, tiles, maps, coverages, synchronous and asynchronous processes, jobs, HEAD, 304, 204, size limits, and error negotiation. Ensure that 204 and 304 responses omit both default `Content-Type` headers and response bodies. In the Fiber example, `apiHandler` shares `sendPlan` with legacy routes, copies request strings, and decodes the request body only during `Handle`.

Run the example adapter suites with the race detector:

```bash
go test -race ./examples/internal/nethttp
(cd examples/fiber3 && go test -race ./...)
(cd examples/gin && go test -race ./...)
```

## Next steps

- [Publish an OGC API](ogc-api.md) to configure `api.Engine` resources and snapshots.
- [Connect a WMS or WMTS backend](provider-guide.md) to implement `server.Handlers` callbacks.
- [Handle conditional reads](conditional-responses.md) for `If-None-Match`, 204, 304, and `Vary` handling.
- [Size a deployment for concurrent requests](high-concurrency.md) for concurrency limits and timeouts.
