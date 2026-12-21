# v0.2.3 release notes

English · [简体中文](release-v0.2.3.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 21, 2026. Hosts can inspect WFS and WCS requests before loading a catalog, then execute the same request against the resources the caller may access. Existing handlers, Reader contracts and import paths remain available.

## Upgrading from v0.2.2

The core requires Go 1.24.0 or later and uses only the standard library. Use keyed literals for public structs with new optional fields. In a module that imports a package such as `github.com/mapseekai/ogc-api/api`, run the following commands.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.3
GOWORK=off go mod verify
GOWORK=off go test ./...
```

The [README program](../README.md) prints `200 Roads`. The workspace and HTTP examples require Go 1.25 or later. The Gin and Fiber modules in the tagged source still pin v0.2.2 for standalone builds. Run the commands above in each example module to test v0.2.3.

## Choosing the new options

- **WFS requests.** Call `wfs.Parse` or `wfs.ParseDecoded`, select an authorized catalog and call `Engine.HandleParsed`. Treat selectors as untrusted. Standalone parsing can report syntax errors before catalog errors and rejects empty items in `ACCEPTFORMATS`. The existing `Handle` keeps its validation order.
- **WCS requests.** Use `ParsePolicy.Parse` or `ParseDecoded` before loading coverage metadata. Execute with the same policy through `Service.HandleParsed`. Check parameter errors with `errors.Is`. The service checks native CRS, formats and extent intersection during binding.
- **Numeric filters.** Set `XMLFilter.ExactNumbers` to preserve values such as `9007199254740993` in FES Number comparisons. The default still uses float64. Set `cql2.Options.AlwaysQuotePropertyNames` to quote all field names when encoding Text.
- **Public features.** Use `Collection.Publication` for consistent XML names and IDs. Configure trusted paging URLs with `PageEndpoint`. Use `GeoJSONID` to map output IDs independently and `GeoJSON.RawFeatures` to supply just an internal ID and a complete Feature. This mode is mutually exclusive with `PreserveFeatures`.
- **Discovery.** Use `api.EncodeLandingPage` or `api.EncodeConformance` to encode only the declared links or classes within a separate byte budget. `EncodeDiscovery` still generates the full document set.
- **WMTS.** Pass the order returned by `wmts.NewWebMercator` to `CapabilitiesMetadata.MatrixOrder`. Only 256-pixel grids within zoom levels 0–24 declare GoogleMapsCompatible.

See [protocol support](compatibility.md) for scope and configuration. The existing WMTS and Features suite limitations still apply. Service certification requires separate deployment tests.
