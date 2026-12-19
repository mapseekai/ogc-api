# Where the protocols share code

English · [简体中文](ponytail-review.zh-CN.md) · [Documentation](README.md)

Use this map when a change affects more than one protocol. Start at the layer that owns the rule.

| Rule | Implementation | What stays protocol-specific |
| --- | --- | --- |
| Query decoding, lists, numeric inputs | [kvp](../kvp/) | WMS and WMTS parameter names |
| Versions, dimensions, limits | [owscore](../owscore/) | Axis order, matrix bounds, operation rules |
| XML escaping and size limits | [xmlutil](../internal/xmlutil/) | Capabilities and exception elements |
| Payloads, headers, validators, completion | [response](../response/) | Which operations allow each status |
| HTTP request and stream behavior | [adaptertest](../adaptertest/) | Framework ownership and deferred reads |

The WMS and WMTS parsers validate against their own catalogs. API Maps and API Tiles can call the same backends through [provider bridges](ogc-api.md#share-a-tile-reader-or-renderer). Sharing a renderer does not change the wire axis order.

Publish a catalog once and reuse its indexes for reads. Attach per-request cancellation and cleanup to the plan. Keep a provider alive while any old snapshot can still call it. See [the request lifecycle](architecture.md).

Run `make test` to exercise the workspace. Run `make consumers` to verify package boundaries outside it.
