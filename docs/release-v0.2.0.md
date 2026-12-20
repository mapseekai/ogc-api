# v0.2.0 release notes

English · [简体中文](release-v0.2.0.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 19, 2026. This release adds read-only WFS and WCS endpoints and gives hosts more control over protocol compatibility. The core uses the Go standard library and requires Go 1.24.0 or later.

## Upgrade from v0.1.0

Run these commands in a module that imports a [public package](public-api.md).

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.0
GOWORK=off go mod verify
GOWORK=off go test ./...
```

Keep existing import paths and provider methods. Use keyed struct literals for configuration and options. New optional fields can break positional literals. Existing entry points retain their defaults. The [README program](../README.md#add-the-library-to-a-go-module) prints `200 Roads`.

## New read-only endpoints

| Package | Requests and results | Host responsibilities |
| --- | --- | --- |
| [wfs](../wfs/engine.go) | WFS 2.0.0 over GET KVP and POST XML. Discover types, describe their schema, and read GML 3.2 or GeoJSON. | Authorize a catalog, declare fields, and page one feature type per query. Evaluate ResourceId or scalar filters and keep IDs stable. Supply CRS84 or CRS84h coordinates. |
| [wcs](../wcs/service.go) | WCS 1.0.0 over GET KVP. Describe coverages and retrieve GeoTIFF windows. | Publish a north-up native grid, read and resample the window, fill out-of-coverage cells, and encode the raster. |

Call `Finish` on each response plan, including interrupted transfers. See the [protocol matrix](compatibility.md) for limits and GDAL checks. Feature writes and locking remain outside these profiles.

## Optional changes for existing services

- Use `server.NewWithOptions` for WMS and WMTS parsing and exceptions. Publish a named WMS 1.3.0 root layer or configure WMTS layer bounds and matrix order. Pass decoded parameters through `Engine.HandleParams`.
- Bind visible collections on demand with `api.Catalog.ResolveCollection`. Build group discovery and OpenAPI documents with `api.EncodeDiscovery`. Keep authorization in the host.
- Use `features.EncodeCollection` to validate a bounded page before sending headers. Keep `features.Stream` for incremental responses.
- Enable quoted CQL2 names, strict datetime parsing, leap seconds, combined format and Accept negotiation, or custom Problem Details independently. See the [resource API guide](ogc-api.md).

## Examples and verification

Workspace development and the framework examples require Go 1.25 or later. At tagging, the standalone Gin and Fiber modules pin v0.1.0 and the workspace uses local sources. To test the release independently, run the following in a disposable checkout.

```sh
for example in gin fiber3; do
  (
    cd "examples/$example" || exit 1
    export GOWORK=off
    go get github.com/mapseekai/ogc-api@v0.2.0 && go test -mod=readonly ./...
  ) || exit 1
done
```

The [known issues](../KNOWN_ISSUES.md) retain the WMTS pixel exception discrepancy and limits of the Features evidence. No new official ETS run or OGC certification is claimed. Follow the [release policy](release-policy.md) and retain the [third-party notices](../THIRD_PARTY_NOTICES.md) when redistributing validation files.
