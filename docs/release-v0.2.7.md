# v0.2.7 release notes

English · [简体中文](release-v0.2.7.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 29, 2026

## WMS operation links

Clients can append request parameters directly to the GET links in a decoded capabilities document. In WMS 1.0.0, 1.1.0, 1.1.1 and 1.3.0, a path ending in `&` now gets a query delimiter. A query value ending in `?` keeps that character. For example, appending `SERVICE=WMS` to the link for `/wms?tenant=a?` now produces `/wms?tenant=a?&SERVICE=WMS`. Refresh cached capabilities after upgrading.

## Upgrading from v0.2.6

The core still requires Go 1.24.0 or later. Run these commands in the module that imports the library.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.7
GOWORK=off go test ./...
```

- **Publication.** Remove fragments from public URLs. Use `%23` for a literal hash. Unbound static resources return 404. Check [WMTS limits](../KNOWN_ISSUES.md) before publishing a restricted matrix set with a zero maximum row or column.
- **Spatial requests.** Check native axis order and dimensions for the selected CRS. In raw Maps `collections` queries, separate IDs with literal commas and encode commas inside an ID as `%2C`. With a declared feature CRS, remove geometry-level `crs` members, including those in nested collections. Test coordinates and bounding boxes at exact boundaries. For raw WFS GeoJSON, match the [public feature ID](wfs-options.md).
- **Providers and adapters.** A backend failure joined with EOF now fails the read. Cleanup errors preserve the primary status and remain available for diagnostics. The engine guards against duplicate stream closes. Call `Plan.Finish` with the bytes read from the body and the transfer error, including on a short write. See the [adapter guide](adapter-guide.md).
- **Feature queries.** The API engine prepares the query policy when binding a collection. For direct use, call `parse, err := options.PrepareQuery()`, check the error and reuse `parse(values)` concurrently. Prepare again after changing the policy. The existing `features.ParseQuery` validates the supplied options on every call. See the [OGC API guide](ogc-api.md).
