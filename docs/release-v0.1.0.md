# v0.1.0 release notes

English · [简体中文](release-v0.1.0.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 19, 2026. This is the first non-prerelease version of the Go module. Use it to add OGC endpoints to an existing application. The core uses the standard library and requires Go 1.24.0 or later.

## Install or upgrade

In a Go module that imports the library, run the following commands.

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.1.0
GOWORK=off go mod verify
GOWORK=off go test ./...
```

Import [a public subpackage](public-api.md), such as `api` or `server`. The [landing page example](../README.md#add-the-library-to-a-go-module) prints `200 Roads`. To try the combined service without cloning the repository, run `go run github.com/mapseekai/ogc-api/examples/ogcapi@v0.1.0` and follow the [demo requests](../README.md#run-the-sample-service).

## Changes since rc.2

The runtime code and public declarations are unchanged. Keep existing provider methods and import paths. This release adds a regression test for WMTS pixel limits and documents the distinction between library releases and service certification. If upgrading from rc.1, review the [paging, caching, and error changes](release-v0.1.0-rc.2.md#upgrade-from-rc1).

Use Go 1.25 or later for the source workspace and framework examples. At tagging, the standalone Gin and Fiber modules pin rc.2. The workspace uses the local core. To test v0.1.0 independently, run the following in a disposable checkout from the repository root.

```sh
for example in gin fiber3; do
  (
    cd "examples/$example" || exit 1
    export GOWORK=off
    go get github.com/mapseekai/ogc-api@v0.1.0 && go test -mod=readonly ./...
  ) || exit 1
done
```

The module is still at major version zero. Pin the version and check the [changelog](../CHANGELOG.md) before upgrading.

## What the release covers

The [protocol matrix](compatibility.md) lists WMS, WMTS, discovery, read-only Features, collection tiles, maps, draft coverage reads, and processes. Applications supply authorization, storage, filtering, coordinate transformations, rendering, and durable job management. Feature writes, WFS, and WCS are outside this release.

The [release policy](release-policy.md) separates Go engineering checks from deployment conformance. The [known issues](../KNOWN_ISSUES.md) retain the WMTS exception discrepancy, official Features failures and development-suite limits. No new official ETS run or OGC certification is claimed. Preserve the [third-party notices](../THIRD_PARTY_NOTICES.md) when redistributing the validation files.
