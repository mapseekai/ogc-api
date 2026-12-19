# Connect a WMS or WMTS backend

English · [简体中文](provider-guide.zh-CN.md) · [Documentation](README.md)

Register resources in a catalog and supply callbacks in `server.Handlers`. The engine checks each request against the catalog before it calls your code.

## Try the demo endpoints

Start [the combined server](../README.md#run-the-sample-service). Fetch the capabilities document first. Look for the layer named `world`.

```bash
curl --fail 'http://127.0.0.1:8080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetCapabilities' -o wms.xml
```

Request the same geographic extent as the README map. WMS 1.3.0 uses latitude first for EPSG:4326, so the first coordinate here is the southern latitude.

```bash
curl --fail 'http://127.0.0.1:8080/wms?SERVICE=WMS&VERSION=1.3.0&REQUEST=GetMap&LAYERS=world&STYLES=&CRS=EPSG:4326&BBOX=-5,-10,5,10&WIDTH=400&HEIGHT=200&FORMAT=image/png' -o wms-map.png
```

For a 256 by 256 tile, request row 1 and column 2 from the `L00` matrix. Quote the URL so the shell passes every parameter to curl.

```bash
curl --fail 'http://127.0.0.1:8080/wmts?SERVICE=WMTS&VERSION=1.0.0&REQUEST=GetTile&LAYER=world&STYLE=default&FORMAT=image/png&TILEMATRIXSET=local&TILEMATRIX=L00&TILEROW=1&TILECOL=2' -o wmts.png
```

If an image viewer rejects the file, inspect the response headers and body. WMS can return an XML exception with a successful HTTP status. Compare the requested CRS and format with the capabilities document.

## Build a WMTS engine

This package publishes layer `world` with style `default`. Matrix `L00` has three columns and two rows. Replace the example URL with your public endpoint.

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

Supply a callback that returns a PNG. Test column 2 and row 1 first. Column 3 falls outside the grid.

For WMS, pass a `wms.Catalog` as the first argument of `server.NewSnapshot` and supply `GetMap`. To publish both protocols, pass both catalogs. [demo.Config](../examples/demo/demo.go) includes REST templates and all four callbacks.

## Choose a callback

| Handler | Request | Inputs |
| --- | --- | --- |
| `GetMap` | `*wms.MapRequest` | Ordered layers, styles, CRS, extent, dimensions, size, format |
| `GetWMSFeatureInfo` | `*wms.FeatureInfoRequest` | Map, query layers, pixel, output format |
| `GetTile` | `*wmts.TileRequest` | Layer, style, matrix set, matrix, row, column, dimensions |
| `GetWMTSFeatureInfo` | `*wmts.FeatureInfoRequest` | Tile, pixel, information format |

Preserve the requested order. Check [axis and matrix rules](compatibility.md) before querying storage. Declare values, defaults, and units for each dimension. Use `Dimension.Validate` when the backend resolves intervals or nearest values.

## Return bytes or a stream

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

Use the exact byte count when known. Use `response.UnknownLength` for a stream of unknown size. A length of zero means zero bytes. Return the negotiated media type. Keep slices immutable until the plan finishes. After handing off a stream, leave it open for the transport.

Pass the context to blocking calls so the storage client can stop on cancellation. Keep internal diagnostics out of public errors. See [conditional responses](conditional-responses.md) for 204 and 304.

## Publish changes

Build a snapshot for the caller's authorized view. Provide public service URLs for capabilities documents. Check that every advertised layer, style, grid, and format has a working backend. Register `server.Static` for a fixed catalog. For multiple scopes, select a snapshot using the trusted scope passed to the provider.

Use [adapter tests](adapter-guide.md#test-your-adapter) to verify the HTTP result. For resource APIs, see [Features and collection paging](pagination.md).
