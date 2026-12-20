# Connect an HTTP server

English · [简体中文](adapter-guide.zh-CN.md) · [Documentation](README.md)

| Server | Entry point | Handler |
| --- | --- | --- |
| Standard library | [net/http](../examples/nethttp/main.go) | [Handler and APIHandler](../examples/internal/nethttp/handler.go) |
| Gin | [Gin](../examples/gin/main.go) | `gin.WrapH` around the standard handler |
| Fiber v3 | [Fiber](../examples/fiber3/main.go) | [Private handler](../examples/fiber3/handler.go) |

The shared handler lives under `examples/internal`. Implement the equivalent in your own module. See [the combined router](../examples/ogcapi/main.go) for both API families.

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

Set `server.Config.AllowHEAD` to accept HEAD on the WMS and WMTS endpoints. For a shared `/ows` endpoint, use `server.Endpoint{}` and let `SERVICE` select the protocol. Set `Scope` from a trusted route or authenticated identity.

## Pass a request to the engine

1. Pass the request context and method. Preserve `r.URL.RawQuery` and `r.URL.EscapedPath()`. Rebuilding a query can lose duplicate keys and escaped commas.
2. Copy strings borrowed from pooled framework buffers. A literal plus in a path stays a plus. Let the engine decode each segment once.
3. Join all field lines of `Accept`, `If-None-Match`, `Accept-Encoding`, and `Prefer` in arrival order with `, `. A second `Accept: application/json;q=0` can exclude JSON even after `Accept: */*`. Keep quoted commas intact. The engine skips empty `Accept` list elements within its 8192-byte limit. A list containing only commas and spaces returns 406. For process execution, also pass the body and content type.
4. Call `Handle`. Handle Go errors before committing headers. If you receive a plan, use its status even when `ProtocolError` contains a diagnostic.

## Send the response

The following package adapts a resource engine to `net/http`. Register `APIHandler(engine, "public")` at `/ogc/` for a public snapshot with that prefix. For protected collections, derive the scope from authenticated middleware on each request.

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
	defer func() {
		// A second Finish is harmless. This also covers a panic during Read.
		_ = plan.Finish(0, errors.New("transport interrupted before completion"))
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
	n, sendErr := io.Copy(w, plan.Body)
	if err := plan.Finish(n, sendErr); err != nil {
		// The client already received the headers. Abort the transfer.
		panic(http.ErrAbortHandler)
	}
}
```

If a stream fails after headers go out, abort the transfer. A second error document corrupts the first response. See [writePlan](../examples/internal/nethttp/handler.go) for the complete failure path.

## Adapt the lifecycle to Fiber

Fiber can read after the handler returns. The [Fiber example](../examples/fiber3/handler.go) tracks bytes in `asyncBody` and receives the final error through `CloseWithError`. Transfer ownership to the stream wrapper and call `Finish` when transmission ends. If setup fails before transfer, finish the plan in the handler. Configure read, write, and idle deadlines.

## Test your adapter

Start a loopback listener and register cleanup with `t.Cleanup`. Pass the factory to `adaptertest.Run` for WMS and WMTS or `adaptertest.RunAPI` for resource routes. The tests exercise errors, cancellation, validators, HEAD, and streaming over TCP.

```bash
go test -race ./examples/internal/nethttp
(cd examples/fiber3 && go test -race ./...)
(cd examples/gin && go test -race ./...)
```
