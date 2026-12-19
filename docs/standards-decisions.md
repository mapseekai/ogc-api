# Protocol decisions and sources

English · [简体中文](standards-decisions.zh-CN.md) · [Documentation](README.md)

## WMS and WMTS

Use the published [WMS](https://www.ogc.org/standards/wms/) and [WMTS](https://www.ogc.org/standards/wmts/) specifications for operation and exception rules. The [support table](compatibility.md) records the implemented versions.

| Service | OGC document |
| --- | --- |
| WMS 1.0.0 | 00-028 |
| WMS 1.1.0 | 01-047r2 |
| WMS 1.1.1 | 01-068r3 |
| WMS 1.3.0 | 06-042 |
| WMTS 1.0.0 | 07-057r7 |

## Interpret wire values

- Split lists before URL decoding. This preserves escaped commas in identifiers and empty entries in ordered style lists.
- Keep the wire bbox and the interpreted XY bounds separately. WMS 1.3.0 takes axis order from the CRS. Earlier releases use the legacy convention.
- Preserve WMTS matrix labels. A tile outside the matrix or layer limits differs from a pixel outside a valid tile. The latter uses `PointIJOutOfRange`. See [the WMTS suite discrepancy](cite-results-2026-10-15.md).
- Generate advertised REST resources from the same templates that match requests. Keep version negotiation in capabilities handling and encode exception reports for the selected version.

Run `make schema` to check XML locally. [schemas.lock.json](schemas.lock.json) records the sources and digests. A well-formed XML document alone cannot establish protocol compliance.

## Resource APIs

| Source | Decision |
| --- | --- |
| [Common 1.0](https://docs.ogc.org/is/19-072/19-072.html) | Generate links and discovery documents from the authorized snapshot. |
| [Features 1.0.1](https://docs.ogc.org/is/17-069r4/17-069r4.html) | Cap an excessive positive limit under `/req/core/fc-limit-response-1`. Accept four or six bbox coordinates. |
| [Features Part 2](features-crs.md) | Keep bbox interpretation independent of output CRS. |
| [Features Part 3](features-filtering.md) | Parse a bounded CQL2 subset. The provider evaluates predicates. |
| [Tiles 1.0](https://docs.ogc.org/is/20-057/20-057.html) | Publish regular collection grids with explicit limits. |
| [Maps 1.0](https://docs.ogc.org/is/20-058/20-058.html) | The renderer derives a missing size while preserving aspect ratio. |
| [Coverages draft](https://docs.ogc.org/DRAFTS/19-087.html) | Pin the read subset to 19-087, version 1.0.0rc4. |
| [Processes 1.0](https://docs.ogc.org/is/18-062r2/18-062r2.html) | Default to raw output. Negotiate async execution with Prefer. Return 201 for submission and `result-not-ready` for unfinished results. |

Consult the [Processes schemas](https://schemas.opengis.net/ogcapi/processes/part1/1.0/openapi/schemas/) for document shapes. See [conditional reads](conditional-responses.md) for HTTP semantics.

## Implementation references

The original review compared version handling in [MapProxy](https://github.com/mapproxy/mapproxy), request models in [go-tileproxy](https://github.com/flywave/go-tileproxy), XML and CRS types in [ogc-osgeo](https://github.com/flywave/ogc-osgeo), and parsing in [ogc-specifications](https://github.com/PDOK/ogc-specifications). The core uses the Go standard library.
