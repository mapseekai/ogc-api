# Connect a WMS or WMTS backend

English · [简体中文](provider-guide.zh-CN.md) · [Documentation](README.md)

Use `server.Engine` to publish WMS and WMTS services from your map and tile backends. You need a catalog describing your resources and callbacks for `server.Handlers`. The engine validates every request against the catalog before calling your code.

## Try the demo endpoints

Start [the combined sample service](../README.md#run-the-sample-service). Fetch the capabilities document first and look for the `world` layer.

```bash
curl --fail 'http://127.0.0.1:8080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetCapabilities' -o wms.xml
```

Request a map for the README extent. WMS 1.3.0 puts latitude first for `EPSG:4326`, so the first coordinate is the southern latitude.

```bash
curl --fail 'http://127.0.0.1:8080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetMap&LAYERS=world&STYLES=&CRS=EPSG:4326&BBOX=-5,-10,5,10&WIDTH=400&HEIGHT=200&FORMAT=image/png' -o wms-map.png
```

Request row 1 and column 2 from the `L00` matrix to fetch a 256 by 256 tile. Quote the URL so the shell passes every query parameter to `curl`.

```bash
curl --fail 'http://127.0.0.1:8080/wmts?SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetTile&LAYER=world&STYLE=default&FORMAT=image/png&TILEMATRIXSET=local&TILEMATRIX=L00&TILEROW=1&TILECOL=2' -o wmts.png
```

If an image viewer rejects the output file, inspect the response headers and body. WMS can return an XML exception with a 200 status code. Compare the requested CRS and format against the capabilities document.

## Build a WMTS engine

This package publishes layer `world` with style `default` and matrix `L00` (three columns by two rows). Replace `WMTSURL` with your public endpoint.

```go
package integration

import (
	"context"

	"github.com/mapseekai/ogc-api/owscore"
	"github.com/mapseekai/ogc-api/response"
	"github.com/mapseekai/ogc-api/server"
	"github.com/mapseekai/ogc-api/wmts"
)

func NewTileEngine(
	readTile func(context.Context, *wmts.TileRequest) (response.Payload, error),
) (*server.Engine, error) {
	catalog := wmts.Catalog{
		Service: owscore.Service{Title: "Tile service"},
		Layers: map[string]wmts.Layer{
			"world": {
				Title:        "World",
				DefaultStyle: "default",
				Styles: map[string]owscore.Style{
					"default": {Title: "Default"},
				},
				Formats: []string{"image/png"},
				MatrixSets: map[string]wmts.MatrixLink{
					"local": {},
				},
			},
		},
		MatrixSets: map[string]wmts.MatrixSet{
			"local": {
				Title: "Local grid",
				CRS:   "urn:ogc:def:crs:EPSG::3857",
				Matrices: map[string]wmts.Matrix{
					"L00": {
						ScaleDenominator: 1000,
						TopLeftCorner:    [2]float64{0, 1000},
						TileWidth:        256,
						TileHeight:       256,
						MatrixWidth:      3,
						MatrixHeight:     2,
					},
				},
			},
		},
	}
	snapshot, err := server.NewSnapshot(nil, &catalog)
	if err != nil {
		return nil, err
	}
	return server.New(server.Config{
		Catalog:  server.Static(snapshot),
		WMTSURL:  "http://127.0.0.1:18080/wmts",
		Handlers: server.Handlers{GetTile: readTile},
	})
}
```

Pass a `readTile` callback that reads from your files, cache, or object store and returns a PNG payload. Test column 2 and row 1 first. Column 3 falls outside the grid and is rejected by the engine.

For WMS, pass a `*wms.Catalog` as the first argument to `server.NewSnapshot` and register `GetMap`. To serve both protocols from one engine, pass both catalogs. See [demo.Config](../examples/demo/demo.go) for REST templates and all four callbacks.

## Choose a callback

Each callback takes a `context.Context` and returns `(response.Payload, error)`.

| Handler | Request | Inputs |
| --- | --- | --- |
| `GetMap` | `*wms.MapRequest` | Ordered layers, styles, CRS, extent, dimensions, size, and format |
| `GetWMSFeatureInfo` | `*wms.FeatureInfoRequest` | Map request, query layers, pixel position, and output format |
| `GetTile` | `*wmts.TileRequest` | Layer, style, matrix set, matrix, row, column, and dimensions |
| `GetWMTSFeatureInfo` | `*wmts.FeatureInfoRequest` | Tile request, pixel position, and information format |

Preserve the requested order and check [Protocol support](compatibility.md) for axis ordering and matrix rules before querying storage.

Use `owscore.Dimension` to declare units, defaults, allowed values, and `Current`, `MultipleValues`, or `NearestValue` rules. Implement `Validate(context.Context, string)` for custom intervals or nearest values. WMS validation writes resolved values per layer into `MapRequest.LayerDimensions` and populates the default `InfoFormat` for feature info queries. WMTS validation writes values into `TileRequest.Dimensions`. Keep shared validation closures concurrency-safe.

## Return bytes or a stream

Return in-memory bytes or a streaming reader from your callbacks.

```go
package integration

import (
	"io"

	"github.com/mapseekai/ogc-api/response"
)

func PNGBytes(data []byte) response.Payload {
	return response.Bytes("image/png", data)
}

func PNGStream(body io.ReadCloser, size int64) response.Payload {
	payload := response.Stream("image/png", body, size)
	payload.Cache.ETag = `"tile-revision-42"`
	payload.Cache.CacheControl = "public, max-age=3600"
	return payload
}
```

Pass the exact byte count when known so `response.Plan` sets `Content-Length`. Pass `response.UnknownLength` (`-1`) for a stream of unknown size. A length of `0` represents an empty body. `Cache` also supports `LastModified`, and `Payload` supports `ContentEncoding`. The engine validates media types and response header values.

Returning a payload transfers ownership to the engine and adapter, even when paired with an error. Keep `response.Bytes` slices immutable until `Plan.Finish` completes, and leave streams open after handoff. Pass `response.Plan` by pointer, finish reading the body before calling `Finish`, and use `OnFinish` for observation or cleanup. Call `Finish` once on every exit path, including HEAD, 204, 304, and send errors.

Pass the request context to blocking storage calls so cancellation stops work promptly, and configure connection deadlines such as `WriteTimeout` on the host server. See [Handle conditional reads](conditional-responses.md) for 204 and 304 responses.

## Publish catalogs and authorize access

Verify that every advertised layer, style, matrix set, and format has a working backend, and set trusted public service URLs for capabilities documents.

- Use `server.Static` for a fixed catalog.
- For multiple authorization scopes, implement `CatalogProvider(ctx, scope)` and return a snapshot filtered for the trusted scope. Application identity can travel on the request context.
- For dynamic updates, swap snapshots with `atomic.Pointer[server.Snapshot]` or your existing cache. Build and validate the next snapshot before replacing the active reference.

By default, `server.Managed` generates Capabilities XML from the catalog and registered handlers. To serve pre-encoded XML, select `server.Encoded` and register `EncodedCapabilities`. That callback receives a `server.CapabilitiesRequest`, and the engine checks the content type, byte limit, XML root element, namespace, and version. When your catalog declares `UpdateSequence`, implement `CompareUpdateSequence(requested, current)` to return a negative number, zero, a positive number, or an error.

## Handle errors, timeouts, and observer events

Use `owscore.Fail(kind, locator, safeMessage)` for client-facing errors. The engine converts internal errors to safe exception documents and keeps internal diagnostics out of client responses.

`Config.Timeout` covers catalog lookup, callbacks, and normal body reading. Error documents receive a separate 1-second read window under the parent request context and still respect parent cancellation.

| Event | Meaning |
| --- | --- |
| `reject` | No concurrency slot was available |
| `start` | The engine admitted the request |
| `business` | Protocol dispatch finished. Validation can end this stage before the content callback runs. |
| `handoff` | Response plan passed to the adapter |
| `finish` | Server-side transfer and cleanup finished |

A successful request with one provider callback emits `start`, `business`, `handoff`, then `finish`. If the first plan still holds the only slot, the second request emits only `reject`. The host must call `Finish` on every returned plan, including the rejection plan.

Make observers concurrency-safe and fast. `ProtocolError` holds the protocol outcome, `Error` holds processing and transfer errors, and `BytesRead` records bytes read from the body. If an external hook panics, the engine closes any payload it still owns before propagating the panic. The adapter cleans up any plan already handed off.

## Next steps

- [Connect an HTTP server](adapter-guide.md) to expose your engine and run TCP adapter tests.
- [Publish an OGC API](ogc-api.md) to share `tiles.Reader` or `maps.Renderer` with resource APIs.
- [Page through features and catalogs](pagination.md) to configure `Catalog.CollectionPaging` and `features.Options.OffsetPagination`.
- [Handle conditional reads](conditional-responses.md) to return 204 and 304 responses.
