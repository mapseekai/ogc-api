# Public Go packages

English · [简体中文](public-api.zh-CN.md) · [Documentation](README.md)

Import subpackages of `github.com/mapseekai/ogc-api`. The core requires Go 1.24.0. Workspace development and the Gin and Fiber examples require Go 1.25.0.

| Packages | Contract | Available in |
| --- | --- | --- |
| `wfs`, `wcs` | Read-only feature queries and native-grid coverage retrieval | [v0.2.0](release-v0.2.0.md) |
| `api`, `server`, `response` | Engines, snapshots, response ownership, and completion | v0.1.0-rc.1 |
| `common`, `cql2`, `features` | Resource metadata, typed filters, and read-only feature queries | v0.1.0-rc.1 |
| `tiles`, `maps`, `coverages`, `processes` | Providers for tiles, rendering, draft coverage reads, and execution | v0.1.0-rc.1 |
| `kvp`, `owscore`, `wms`, `wmts`, `exception` | Parameter parsing, service descriptions, operations, and exception documents | v0.1.0-rc.1 |
| `adaptertest` | HTTP contracts for host tests, with fixtures built from `examples/demo` | v0.1.0-rc.1 |
| `providertest` | Reader contracts against your fixture | [v0.1.0-rc.2](release-v0.1.0-rc.2.md) |

Test packages belong in test code. The runtime has no dependency on web frameworks or demo providers. Packages under `internal` are private. Examples, scripts, and fixtures carry no import compatibility guarantee.

## Upgrade a consumer

Pin a version and review the [changelog](../CHANGELOG.md). Use keyed struct literals so new optional fields do not break builds. During v0 development, prefer separate capabilities over adding required methods to existing Reader and Renderer interfaces. Document replacements and migrations before removing a contract.

Run `make tools` and `make apidiff`. The comparison checks all 19 public packages in `v0.2.0`, including `adaptertest` and `providertest`. Missing packages or incompatible declarations fail the check. Update the baseline in [check_api.py](../scripts/check_api.py) after publication. New packages enter the comparison when the baseline includes them.

`make consumers` checks standalone modules and calls the current library from an external module. Request tests cover defaults, errors, validators, and resource ownership that declaration comparisons cannot detect.

## Test a Reader

[ExampleCheckFeatures](../providertest/features_test.go) uses a stable fixture with string IDs. Build a query with `features.ParseQuery`. Pass the complete ordered list of expected IDs after filtering. Start at the first cursor page or `offset=0`. Each nonterminal fixture page must contain a feature.

The helper checks paging, item lookup, EOF, early close, a pre-canceled `Next`, and CRS acknowledgements. Use known coordinates for projection tests. Test cancellation during blocking I/O separately.

## Diagnose feature limits

Starting with rc.2, use `errors.Is(err, features.ErrFeatureTooLarge)` with `EncodeFeature`, stream read errors, or `Plan.ProtocolError`. An oversized single feature returns a generic 500. If streaming has started, abort the transfer and call [Finish](../response/plan_test.go) with the transfer error.
