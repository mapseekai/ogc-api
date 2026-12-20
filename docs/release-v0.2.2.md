# v0.2.2 release notes

English · [简体中文](release-v0.2.2.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 20, 2026. Hosts can now publish collection metadata, supply decoded queries, and reuse typed filters without rebuilding HTTP requests. The core still requires Go 1.24.0 or later and uses only the standard library. Import paths and Reader contracts stay the same.

## Upgrading from v0.2.1

Use keyed struct literals when constructing public types. This release adds optional fields to request, configuration, and feature structs. Existing code that uses positional literals may need to specify field names. Run these commands in a module that imports a public package such as `github.com/mapseekai/ogc-api/api`.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.2
GOWORK=off go mod verify
GOWORK=off go test ./...
```

The [README program](../README.md) prints `200 Roads`. The workspace and HTTP examples require Go 1.25 or later. In the v0.2.2 source archive, the Gin and Fiber modules still pin v0.2.1 for standalone builds. Run the commands above in each example module to test the published version.

## Integration choices

- [Collection and OpenAPI documents](api-publication.md). Pass authorized metadata to `api.EncodeCollection` or `api.EncodeCollectionPage`. Use `api.EncodeOpenAPI` to describe operations without registering routes. The host still controls visibility and access.
- [Decoded queries](compatibility.md). Use either `api.Input.DecodedQuery` or `RawQuery` for a request. Bound the raw byte length before decoding. For `wcs.Service.HandleDecoded`, preserve parameter order and use `DecodedParameter.Items` for identifiers containing literal commas.
- [CQL2](cql2-extensions.md). Use `ParseWithSource` for literal offsets and `EncodeText` for bounded output. Set either `Properties` or `ResolveProperty`. The Text dialect is opt-in. Errors still match `ErrInvalid`. Only `ErrUnsupported` indicates a disabled capability.
- [WFS](wfs-options.md). Map XML filter references for GET and POST. To preserve feature IDs and numbers, supply a complete GeoJSON feature matching the Reader fields and enable `GeoJSON.PreserveFeatures`.
- [Protocol responses](compatibility.md). Use `wfs.EncodeException` and `wcs.EncodeException` with the same policy as the service. Inspect WMS parameter failures with `errors.Is`. WMTS templates accept trusted public parameters in `FixedQuery`. Keep credentials out of published URLs.

The [protocol matrix](compatibility.md) defines the supported operations. The historical WMTS and Features suite limitations still apply. Local WFS and WCS interoperability tests do not establish service certification.
