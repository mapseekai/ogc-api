# ogc-api

English · [简体中文](README.zh-CN.md)

Build a Go service that publishes spatial data over OGC APIs, WMS, WMTS, WFS, or WCS. You supply the data reader, map renderer, or process executor. The library validates requests, builds discovery documents, and prepares responses for your HTTP server.

[Install](#add-the-library-to-a-go-module) · [Documentation](docs/README.md) · [Protocol support](#protocol-support) · [Go packages](docs/public-api.md) · [Changelog](CHANGELOG.md)

## Run the sample service

Use Go 1.25 or later for the source workspace. Run these commands in a terminal.

```sh
git clone --branch v0.2.6 https://github.com/mapseekai/ogc-api.git
cd ogc-api
go run ./examples/ogcapi
```

Leave the server running. In another terminal, request the point at the origin.

```bash
curl --fail 'http://127.0.0.1:8080/ogc/collections/world/items?bbox=-1,-1,1,1&limit=10'
curl --fail 'http://127.0.0.1:8080/ogc/collections/world/items/origin'
```

The first request returns a GeoJSON `FeatureCollection` with one point. The second returns the `origin` feature. To see which operations the server offers, open its [landing page](http://127.0.0.1:8080/ogc/) or [OpenAPI document](http://127.0.0.1:8080/ogc/api).

### Render a map

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/map?bbox=-10,-5,10,5&width=400&height=200' \
  -o map.png
```

Open `map.png`. Expect a 400 by 200 image. Use `curl -i` for JSON responses or `curl -D -` with `-o map.png` to inspect the headers without printing image data.

### Run a process

```bash
curl --fail \
  -H 'Content-Type: application/json' \
  -d '{"inputs":{"message":"hello"},"response":"document"}' \
  'http://127.0.0.1:8080/ogc/processes/echo/execution'
```

The `echo` process returns this JSON document.

```json
{"result":"hello"}
```

For more requests, see [tiles, coverages, and jobs](docs/ogc-api.md). Press Ctrl+C in the server terminal to stop the demo.

### Troubleshoot the demo

| Symptom | What to check |
| --- | --- |
| Port 8080 is busy | Start the server with `OGC_ADDR=127.0.0.1:18080 go run ./examples/ogcapi`. Use port 18080 in the requests. |
| A resource returns 404 | Start at `/ogc/` and follow the links. The demo publishes `world`. The provider guides use a separate `roads` example. |
| A filter returns 400 | Try `curl --fail 'http://127.0.0.1:8080/ogc/collections/world/items?name=Origin'`. The demo supports `name` and has no `queryables` link. See the [filtering guide](docs/features-filtering.md) for a Reader with CQL2 enabled. |
| Go reports a workspace version mismatch | Use Go 1.25 or later for this checkout. A separate consumer module can use Go 1.24. |

## Add the library to a Go module

The core uses the Go standard library and requires Go 1.24 or later. In an existing module, install v0.2.6.

```bash
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.6
```

Import a package such as `github.com/mapseekai/ogc-api/api`. The module root has no Go package. See the [v0.2.6 release notes](docs/release-v0.2.6.md) for upgrade instructions.

This program reads a landing page without opening a socket. Save it as `main.go` and run `go run main.go`. It prints `200 Roads`.

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"

	"github.com/mapseekai/ogc-api/api"
)

func main() {
	snapshot, err := api.NewSnapshot(api.Catalog{
		Title:   "Roads",
		BaseURL: "https://example.org/ogc",
	})
	if err != nil {
		log.Fatal(err)
	}
	engine, err := api.New(api.Config{Catalog: api.Static(snapshot)})
	if err != nil {
		log.Fatal(err)
	}
	plan, err := engine.Handle(context.Background(), api.Input{
		Method: "GET", EscapedPath: "/ogc/",
	})
	if err != nil {
		log.Fatal(err)
	}
	body, readErr := io.ReadAll(plan.Body)
	if err := plan.Finish(int64(len(body)), readErr); err != nil {
		log.Fatal(err)
	}
	var page struct{ Title string }
	if err := json.Unmarshal(body, &page); err != nil {
		log.Fatal(err)
	}
	fmt.Println(plan.Status, page.Title)
}
```

The example buffers a small document. For large responses, stream the body to the client. Call `Finish` even when the client disconnects or HTTP suppresses the body. See [HTTP integration](docs/adapter-guide.md).

## Choose an integration

| Goal | Start here |
| --- | --- |
| Publish OGC APIs (Features, Tiles, Maps, Coverages, Processes) | [Publish an OGC API](docs/ogc-api.md) and [Reader example](api/config_test.go) |
| Serve WMS or WMTS | [Connect a WMS or WMTS backend](docs/provider-guide.md) |
| Serve read-only WFS or WCS | [Protocol support](docs/compatibility.md) and [public Go packages](docs/public-api.md) |
| Use your own HTTP router | [Connect an HTTP server](docs/adapter-guide.md) for net/http, Gin, and Fiber |
| Set request and concurrency limits | [Size a deployment for concurrent requests](docs/high-concurrency.md) |
| Run tests and repository checks | [Set up the development workspace](docs/dependency-baseline.md) |

## Protocol support

<!-- compatibility:start -->

| Service | Version | Supported operations |
| --- | --- | --- |
| WMS GetCapabilities / GetMap / GetFeatureInfo | 1.0.0, 1.1.0, 1.1.1, 1.3.0 | GET with key-value pairs, XML capabilities and exceptions |
| WMTS GetCapabilities / GetTile / GetFeatureInfo | 1.0.0 | KVP and REST, tile grids and limits |
| WFS GetCapabilities / DescribeFeatureType / GetFeature | 2.0.0, read-only | GET KVP and POST XML, GML 3.2, GeoJSON, ResourceId and scalar comparisons |
| WCS GetCapabilities / DescribeCoverage / GetCoverage | 1.0.0, GET KVP | Native-CRS windows on north-up grids and host-encoded GeoTIFF |
| OGC API Common | 1.0 | JSON discovery and an OpenAPI 3.0.3 description |
| OGC API Features | Part 1, 1.0.1 | Read-only GeoJSON, bbox, datetime, property filters, capped limits, cursors, optional offsets and collection paging |
| OGC API Features CRS | Part 2, 1.0.1 | Opt-in native axes, separate bbox and output CRS, Content-Crs. The Reader transforms coordinates. |
| OGC API Features Filtering | Part 3, 1.0 | CQL2 Text and JSON subset, typed expressions and queryables. The Reader evaluates filters. |
| OGC API Tiles | Part 1, 1.0 | Collection tiles, regular grids, limits and a shared WMTS backend |
| OGC API Maps | 1.0 | Dataset and collection maps, layer selection, size limits and a shared WMS renderer |
| OGC API Coverages | 19-087, 1.0.0rc4 draft | Read, subset axes, select fields, inspect domain, range and schema |
| OGC API Processes | Part 1, 1.0 | Synchronous and asynchronous execution, raw, document and multipart results, external jobs |
| net/http | Standard library | examples/nethttp and real HTTP tests |
| Fiber | 3.5.0 | examples/fiber3 and deferred streaming tests |
| Gin | 1.12.0 | examples/gin with the standard HTTP handler |

<!-- compatibility:end -->

Review the [known issues](KNOWN_ISSUES.md) before deploying. The [release policy](docs/release-policy.md) separates library checks from OGC service certification. WFS and WCS support read-only requests. Feature writes remain outside the release. The host handles authentication, storage, reprojection, and job persistence.

## License

See the [MIT license](LICENSE) and [third-party notices](THIRD_PARTY_NOTICES.md).
