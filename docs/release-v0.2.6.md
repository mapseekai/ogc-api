# v0.2.6 release notes

English · [简体中文](release-v0.2.6.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 21, 2026

- Allow multiple JSON shapes per raw GeoJSON field and approve extra properties per WFS collection.
- Limit WFS link offsets, compute previous links from the requested position and allow whitespace-only values for selected filter extensions.
- Forward numeric tokens from FES to CQL2 Text without expanding exponents.

## Upgrading from v0.2.5

The core requires Go 1.24.0 or later. All new options default to off. Use keyed struct literals. Run these commands in a module that imports the library.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.6
GOWORK=off go test ./...
```

See the [WFS examples](wfs-options.md). Use `JSONKindAny` only when all nested content is public. The page offset limit applies to generated links only. Hosts must validate incoming offsets and filters. For forwarding, enable `LexicalNumbers` on both FES and CQL2. The backend must decide which numbers it can evaluate.
