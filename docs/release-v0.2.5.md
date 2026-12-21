# v0.2.5 release notes

English · [简体中文](release-v0.2.5.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 21, 2026. This release adds optional WFS paging, filtering and output controls. Existing handlers and zero-value defaults remain available. See the [WFS examples](wfs-options.md) for configuration and validation rules.

## Upgrading from v0.2.4

The core requires Go 1.24.0 or later. Use keyed literals for public structs with new fields. In a module importing a package such as `github.com/mapseekai/ogc-api/wfs`, run these commands.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.5
GOWORK=off go mod verify
GOWORK=off go test ./...
```

The workspace and HTTP examples require Go 1.25 or later. In the tagged source, the standalone Gin and Fiber modules still pin v0.2.4. Run the same commands in each example module to use v0.2.5.

## Integration choices

- Allow line breaks per filter extension. Inspect type names for authorization before rejecting multiple XML queries.
- Accept CRS84 windows across the antimeridian. Both page links retain the original window. The Reader must interpret west greater than east.
- Set per-number byte and exponent limits for exact WFS filters and scalar CQL2 literals. Total request and expression budgets still apply.
- Allow objects, nested arrays or exact scalars per raw GeoJSON property. Declaring a shape publishes the entire value, including nested members.

The [protocol matrix](compatibility.md) and existing WMTS and Features suite limitations still apply. Authorization and database dialect conversion remain with the host.
