# v0.2.4 release notes

English · [简体中文](release-v0.2.4.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 21, 2026. This release adds optional WFS routing, filtering and output controls. Existing handlers and zero-value defaults remain available. See the [WFS examples](wfs-options.md) for configuration and validation rules.

## Upgrading from v0.2.3

The core requires Go 1.24.0 or later. Use keyed literals for public structs with new fields. In a module importing a package such as `github.com/mapseekai/ogc-api/wfs`, run these commands.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.4
GOWORK=off go mod verify
GOWORK=off go test ./...
```

The workspace and HTTP examples require Go 1.25 or later. In the tagged source, the standalone Gin and Fiber modules still pin v0.2.3. Run the same commands in each example module to use v0.2.4.

## Integration choices

- Call `Stage` or `StageDecoded` to inspect routing information. Authorize the caller before `Validate` and `HandleParsed`. The host must validate and apply any declared filter extension.
- Use `Publication.EncodedIDCollection` for reversible IDs independent of the public type name. Translate bound filters with `PageFilter` for both paging links.
- Set `Field.FilterType` independently of the published type. Opt into exact numeric output, original decimal spelling or explicit parentheses for nested CQL2 logical operations as needed.
- Replace the raw GeoJSON property allowlist with `RawGeoJSONFields` to declare scalar and array element types separately. Empty Points, mixed dimensions and null geometry have separate controls.

The [protocol matrix](compatibility.md) and existing WMTS and Features suite limitations still apply. Authorization and database dialect conversion remain with the host.
