# Publish an OGC API

English · [简体中文](ogc-api.zh-CN.md) · [Documentation](README.md)

Build a catalog for each authorized set of resources. Set `BaseURL` to the public address, including the deployment prefix. For a landing page at `/ogc/`, use `https://example.org/ogc`.

## Publish a collection

Pass your `features.Reader` to this constructor. It enables a `name` filter on `roads` and sets the default page size to 100.

```go
package application

import (
	"time"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/features"
)

func NewFeatureAPI(publicURL string, reader features.Reader) (*api.Engine, error) {
	snapshot, err := api.NewSnapshot(api.Catalog{
		Title:   "Spatial data service",
		BaseURL: publicURL,
		Collections: []api.Collection{{
			Metadata: common.Collection{ID: "roads", Title: "Roads"},
			Features: &features.Service{
				Reader: reader,
				Options: features.Options{
					DefaultLimit:     100,
					MaxLimit:         1000,
					FilterProperties: []string{"name"},
				},
			},
		}},
	})
	if err != nil {
		return nil, err
	}
	return api.New(api.Config{
		Catalog:       api.Static(snapshot),
		MaxConcurrent: 2048,
		Timeout:       10 * time.Second,
	})
}
```

[Mount the engine](adapter-guide.md) and request `/ogc/collections/roads/items?name=Main&limit=1`. Apply authorization, `bbox`, `datetime`, and property conditions before paging. To add CQL2, [configure the filter policy](features-filtering.md). Handle antimeridian crossings in geographic coordinates.

Return one owned feature per `Next(ctx)` and `io.EOF` at the end. Use string or numeric IDs and JSON geometry and properties. The engine encodes one feature at a time and closes the iterator. See [a working Reader](../api/config_test.go), [paging](pagination.md), and [coordinate systems](features-crs.md).

## Filter by time

Features, Maps, and Coverages accept an RFC 3339 instant or an inclusive interval in `datetime`. Use `../2026-10-14T00:00:00Z` for an open start. Encode a positive offset as `%2B01:00` in a URL.

Use two digits for the hour, a decimal point for fractional seconds, and uppercase `T` and `Z` by default. The engine preserves nanosecond precision. For example, `.1234567890Z` and `.123456789Z` denote the same fraction. A nonzero digit after the ninth place, even on one interval endpoint, returns 400 before the reader or renderer runs. Invalid offsets such as `+24:00` also return 400.

## Find a route

Paths are relative to `BaseURL`. Reads accept GET and HEAD. Inspect `/api` for the OpenAPI 3.0.3 description of your snapshot.

| Resource | Provider or configuration |
| --- | --- |
| `/`, `/api`, `/conformance` | Discovery documents |
| `/collections`, `/collections/{id}` | Collection metadata |
| `/collections/{id}/items`, `/collections/{id}/items/{featureId}` | `features.Reader.Items` and `Item` |
| `/collections/{id}/queryables` | Filter policy |
| `/tileMatrixSets`, `/tileMatrixSets/{id}` | Published grids |
| `/collections/{id}/tiles`, `/collections/{id}/tiles/{tms}` | Tileset metadata |
| `/collections/{id}/tiles/{tms}/{matrix}/{row}/{col}` | `tiles.Reader` |
| `/map`, `/collections/{id}/map` | Dataset and collection renderers |
| `/collections/{id}/coverage`, `/collections/{id}/schema` | Coverage reader and optional schema |
| `/collections/{id}/coverage/domainset`, `/collections/{id}/coverage/rangetype` | Paired CIS metadata |
| `/processes`, `/processes/{id}` | Process descriptions |
| POST `/processes/{id}/execution` | Validator and executor or submitter |
| `/jobs`, `/jobs/{id}`, `/jobs/{id}/results` | Job listing, status, and results |
| DELETE `/jobs/{id}` | Job dismissal |

`common.ValidID` accepts Unicode and escaped slashes. Empty IDs, dot segments, control characters, and malformed UTF-8 fail validation.

## Share a tile reader or renderer

Run the [demo](../README.md#run-the-sample-service). These requests read the same 512 by 128 tile through two protocols.

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/tiles/local/10m/1/1' \
  -o tile.png
```

```bash
curl --fail \
  'http://127.0.0.1:8080/tiles/world/default/local/10m/1/1.png' \
  -o wmts-tile.png
```

Bind existing providers to `server.Handlers`.

```go
handlers.GetTile = tiles.WMTS(tileReader)
handlers.GetMap = maps.WMS(mapRenderer, limits)
```

Supply meters per unit to `tiles.FromWMTS`. Preserve string matrix IDs. WMS passes layer order, styles, dimensions, and normalized XY bounds to the renderer.

For `/map`, set `Catalog.Map` and publish collection maps. Supply `collections` as an ordered list of local IDs or collection URLs from this snapshot. Omit it to draw all available maps in ID order. Empty, duplicate, unknown, or excessive selections return 400. Collection maps reject that parameter.

If the client specifies only width or height, calculate the other dimension before allocating pixels. Check the size budget. Return the actual dimensions, bounds, and CRS. `Content-Bbox` describes the rendered area. Default CRS84 responses can omit `Content-Crs`.

## Read a coverage

The demo returns a temperature field in CoverageJSON.

```bash
curl --fail \
  'http://127.0.0.1:8080/ogc/collections/world/coverage?subset=x(0:1),y(0:1)&properties=temperature'
```

The read subset follows draft 19-087, version 1.0.0rc4. Declare axes and fields first. The Reader handles `bbox`, `bbox-crs`, `datetime`, `subset`, `subset-crs`, `properties`, and `crs`. Use `f` for format selection. Combine a range and a slice with `subset=x(1:10),time("2026-10-14T00:00:00Z")`. The backend decodes and resamples data. Supply `DomainSet` and `RangeType` together as nonempty CIS JSON objects.

## Page through processes

Request `/processes?limit=1&f=json` and follow the supplied `next` link until it disappears. Both `self` and `next` preserve the format override. The default page size is 10 and the maximum is 1000. Use the same authorization scope on each request. See the [page replay example](release-v0.1.0-rc.2.md#replay-a-page).

## Execute a process

Register a validator for each process. The engine checks structure, duplicate keys, names, required inputs, output selection, and transmission modes. Your validator checks schema instances, cardinality, and formats.

Use `Executor` for synchronous work. For `Prefer: respond-async`, register a `Submitter` and an external job reader. Successful submission returns 201, `Location`, and job status. Give jobs a lifetime independent of the submission context. The job system owns persistence, recovery, and concurrency limits.

Omit `outputs` to request all declared outputs. To run a process without returning any outputs, send `"outputs":{}`. In document mode this returns `{}`. When storing `processes.Execute`, preserve the difference between a nil map and an empty map. See the [job migration notes](release-v0.2.1.md).

If you omit `OutputTransmission` or leave it empty, `Service.Normalize` defaults to `value` before and after `Prepare`. Declare `reference` explicitly to allow links.

With both execution modes available, `Prefer: wait=1, respond-async` and `Prefer: respond-async=""` both select a job. The preference name must use ASCII characters. A quoted extension such as `Prefer: example="alpha, respond-async, beta"` leaves the request synchronous. An async-only process always submits a job. The engine sends `Preference-Applied: respond-async` only when it honors that preference.

| Selection | Result |
| --- | --- |
| One raw value, the default | JSON value or stream |
| Multiple raw values | Sequential `multipart/related` parts |
| All references | 204 with `Link` headers |
| Document | JSON, 8 MiB default limit |
| Unfinished job results | 404 with `result-not-ready` |

Use streams or references for large binary results. The library never fetches reference URLs. Check job visibility on every request. Dismissal must preserve job and process IDs.

### Read results and dismiss a job

A client that requests an unknown output at execution gets 400. If a saved output no longer exists when the client reads `/jobs/{id}/results`, the engine returns 500. Inspect `Plan.ProtocolError` on the server and compare the saved selection with the current process description.

Send `Accept: application/json` with `DELETE /jobs/{id}`. Unknown or hidden jobs return 404. For a visible job, an incompatible `Accept` returns 406 before dismissal. For example, `Accept: application/json;q=0, application/json;profile=""` requires an explicit empty `profile` and excludes plain JSON. The engine checks the request context immediately before calling `Dismiss`. If the connection drops after dispatch, check the job status before retrying.

## Replace a catalog

Publish a new snapshot without interrupting active requests.

Create the engine once with `api.Config{Catalog: publication.Load}`. The following function updates the catalog you passed to that engine. If validation fails, the old snapshot stays active.

```go
package application

import "github.com/mapseekai/ogc-api/api"

func Replace(publication *api.AtomicCatalog, catalog api.Catalog) error {
	next, err := api.NewSnapshot(catalog)
	if err != nil {
		return err
	}
	return publication.Publish(next)
}
```

Keep previous providers alive until [in-flight responses finish](high-concurrency.md). Add `Catalog.ConformsTo` entries only for classes you verified on the deployment.

## Optional resource policies

- Set `api.Config.RequireAccept` or call `common.NegotiateIntersection` to require both `f` and `Accept`. An unknown format returns 400. An excluded representation returns 406. By default, `f` takes precedence. `Config.CustomizeProblem` receives a copy of the public problem. Return a 4xx or 5xx status and public fields for an `application/problem+json` response.
- Set `cql2.Options.QuotedPropertyNames` or `features.FilterOptions.QuotedPropertyNames` to match `"road name"` and `"a""b"` against declared queryables. Escaped quotes decode once.
- Use `common.DatetimeOptions.Parse` or set `features.Options.Datetime` to accept lowercase `t` and `z` as well. `AllowLeapSecond` accepts second 60 only at 23:59 UTC on June 30 or December 31. It checks the time window without consulting a historical leap table.
- Call `features.EncodeCollection` before sending headers to validate a full page. Supply positive limits for count, bytes per feature, and total bytes. The encoder closes the page on success and failure. Keep `features.Stream` for incremental delivery.
